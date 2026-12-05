package linkedban

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/remnawave/limiter/internal/api"
	"github.com/remnawave/limiter/internal/config"
)

const storeTimeout = 10 * time.Second

type panel interface {
	GetUserByID(context.Context, int64) (*api.UserData, error)
	GetUserByUsername(context.Context, string) (*api.UserData, error)
	DisableUser(context.Context, int64) error
	EnableUser(context.Context, int64) error
}

type store interface {
	LinkedBanAnchor(context.Context, int64) (int64, error)
	LinkedBanMembers(context.Context, int64) ([]int64, error)
	TrackLinkedBan(ctx context.Context, anchor, userID int64) error
	ForgetLinkedBan(ctx context.Context, anchor int64, userIDs []int64) error
	SetRestoreTimer(context.Context, int64, time.Duration) error
	RemoveRestoreTimer(context.Context, int64) error
	StartLinkedBan(ctx context.Context, anchor, userID int64, duration time.Duration) error
	RemoveLinkedRestoreTimer(context.Context, int64) error
}

type Service struct {
	panel panel
	store store
	gate  chan struct{}
}

type BanResult struct {
	Applied          bool
	RelatedUsernames []string
	Partial          bool
	RestoreAnchor    int64
}

func New(panel panel, store store) *Service {
	return &Service{panel: panel, store: store, gate: make(chan struct{}, 1)}
}

// Lock keeps a ban, manual enable, and restore lease check from crossing.
func (s *Service) Lock(ctx context.Context) (func(), error) {
	select {
	case s.gate <- struct{}{}:
		return func() { <-s.gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func baseName(username string, suffixes []string) string {
	var longest string
	for _, suffix := range suffixes {
		if len(suffix) > len(longest) && len(suffix) < len(username) && strings.HasSuffix(username, suffix) {
			longest = suffix
		}
	}
	return strings.TrimSuffix(username, longest)
}

func (s *Service) relatedUsers(ctx context.Context, user *api.UserData, cfg *config.Config) ([]*api.UserData, error) {
	if cfg.LinkedSubscriptionsMatchTelegramID && (user.TelegramID == nil || *user.TelegramID <= 0) {
		return nil, nil
	}
	suffixes := cfg.LinkedSubscriptionSuffixes
	base := baseName(user.Username, suffixes)
	names := make(map[string]bool, len(suffixes)+1)
	var users []*api.UserData
	var errs []error
	for _, suffix := range append([]string{""}, suffixes...) {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		name := base + suffix
		if names[name] || name == user.Username || baseName(name, suffixes) != base {
			continue
		}
		names[name] = true
		found, err := s.panel.GetUserByUsername(ctx, name)
		switch {
		case api.IsNotFound(err):
		case err != nil:
			errs = append(errs, err)
		case found.ID <= 0 || found.Username != name:
			errs = append(errs, fmt.Errorf("invalid linked user response for %q", name))
		case cfg.LinkedSubscriptionsMatchTelegramID && (found.TelegramID == nil || *found.TelegramID != *user.TelegramID):
		case found.ID != user.ID:
			users = append(users, found)
		}
	}
	return users, errors.Join(errs...)
}

func (s *Service) getUser(ctx context.Context, userID int64) (*api.UserData, error) {
	user, err := s.panel.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.ID != userID || user.Username == "" {
		return nil, fmt.Errorf("invalid user response for %d", userID)
	}
	return user, nil
}

func usernames(users []*api.UserData) []string {
	names := make([]string, len(users))
	for i, user := range users {
		names[i] = user.Username
	}
	return names
}

func (s *Service) RelatedUsernames(ctx context.Context, userID int64, cfg *config.Config) ([]string, error) {
	user, err := s.getUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	related, err := s.relatedUsers(ctx, user, cfg)
	return usernames(related), err
}

// Disable uses one timer for the group and records the accounts it needs to
// restore. Callers hold the lock until the panel and Redis operations finish.
func (s *Service) Disable(ctx context.Context, userID int64, cfg *config.Config, duration time.Duration, automatic bool) (BanResult, error) {
	user, err := s.getUser(ctx, userID)
	if err != nil {
		return BanResult{}, err
	}
	if automatic && user.Status == "DISABLED" {
		return BanResult{}, nil
	}

	related, lookupErr := s.relatedUsers(ctx, user, cfg)
	owner, err := s.store.LinkedBanAnchor(ctx, userID)
	if err != nil {
		return BanResult{}, err
	}
	anchor := owner
	type peerBan struct {
		id      int64
		tracked bool
	}
	var peers []peerBan
	partial := false
	for _, peer := range related {
		peerOwner, err := s.store.LinkedBanAnchor(ctx, peer.ID)
		if err != nil {
			return BanResult{}, err
		}
		if anchor == 0 && peerOwner != 0 {
			anchor = peerOwner
		}
		if peer.Status != "ACTIVE" {
			continue
		}
		if peerOwner == 0 || peerOwner == anchor {
			peers = append(peers, peerBan{id: peer.ID, tracked: peerOwner != 0})
		} else {
			partial = true
		}
	}
	if anchor == 0 {
		anchor = userID
	}
	linked := owner != 0 || anchor != userID || len(peers) > 0
	if linked && cfg.LinkedSubscriptionsMatchTelegramID {
		matches, err := s.groupMatchesTelegramID(ctx, anchor, user, related)
		if err != nil {
			return BanResult{}, err
		}
		if !matches {
			// Keep the previous group's deadline and give this account its own ban.
			linked = false
			partial = len(related) > 0
			peers = nil
		}
	}

	disableErr := s.panel.DisableUser(ctx, userID)
	alreadyDisabled := api.IsAlreadyDisabled(disableErr)
	if automatic && alreadyDisabled {
		return BanResult{}, nil
	}
	if disableErr != nil && !alreadyDisabled {
		return BanResult{}, disableErr
	}

	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.setTimer(storeCtx, anchor, userID, duration, linked); err != nil {
		return BanResult{}, errors.Join(err, s.rollback(ctx, userID, alreadyDisabled))
	}

	errs := []error{lookupErr}
	for _, peer := range peers {
		if err := s.disablePeer(ctx, anchor, peer.id, peer.tracked); err != nil {
			errs = append(errs, fmt.Errorf("linked user %d: %w", peer.id, err))
		}
	}
	err = errors.Join(errs...)
	result := BanResult{Applied: true, RelatedUsernames: usernames(related), Partial: partial || err != nil}
	if linked {
		result.RestoreAnchor = anchor
	}
	return result, err
}

func (s *Service) groupMatchesTelegramID(ctx context.Context, anchor int64, user *api.UserData, related []*api.UserData) (bool, error) {
	if user.TelegramID == nil || *user.TelegramID <= 0 {
		return false, nil
	}
	members, err := s.store.LinkedBanMembers(ctx, anchor)
	if err != nil {
		return false, err
	}
	verified := map[int64]bool{user.ID: true}
	for _, peer := range related {
		verified[peer.ID] = true
	}
	for _, id := range members {
		if !verified[id] {
			return false, nil
		}
	}
	return true, nil
}

func (s *Service) setTimer(ctx context.Context, anchor, userID int64, duration time.Duration, linked bool) error {
	if linked {
		return s.store.StartLinkedBan(ctx, anchor, userID, duration)
	}
	if duration > 0 {
		return s.store.SetRestoreTimer(ctx, userID, duration)
	}
	return s.store.RemoveRestoreTimer(ctx, userID)
}

func (s *Service) rollback(ctx context.Context, userID int64, alreadyDisabled bool) error {
	if alreadyDisabled {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.panel.EnableUser(ctx, userID); err != nil && !api.IsAlreadyEnabled(err) {
		return fmt.Errorf("roll back ban for user %d: %w", userID, err)
	}
	return nil
}

func (s *Service) disablePeer(ctx context.Context, anchor, id int64, tracked bool) error {
	if !tracked {
		if err := s.store.TrackLinkedBan(ctx, anchor, id); err != nil {
			return err
		}
	}
	err := s.panel.DisableUser(ctx, id)
	var status *api.StatusError
	if !tracked && errors.As(err, &status) && status.Code >= 400 && status.Code < 500 {
		// The panel rejected the change. A transport failure can leave the
		// outcome unknown, so keep that account in the recovery group.
		storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
		defer cancel()
		return errors.Join(err, s.store.ForgetLinkedBan(storeCtx, anchor, []int64{id}))
	}
	return err
}

func (s *Service) GroupOf(ctx context.Context, userID int64) (int64, error) {
	return s.store.LinkedBanAnchor(ctx, userID)
}

// RestoreGroup uses the anchor recorded in the timer or the alert, even when
// the anchor account itself is now subject to an individual ban.
func (s *Service) RestoreGroup(ctx context.Context, anchor int64, manual bool) error {
	members, err := s.store.LinkedBanMembers(ctx, anchor)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range members {
		user, err := s.panel.GetUserByID(ctx, id)
		switch {
		case api.IsNotFound(err):
		case err != nil:
			errs = append(errs, err)
		case user.ID != id:
			errs = append(errs, fmt.Errorf("invalid user response for %d", id))
		case user.Status == "DISABLED":
			if err := s.panel.EnableUser(ctx, id); err != nil && !api.IsAlreadyEnabled(err) && !api.IsNotFound(err) {
				errs = append(errs, err)
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}

	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if manual {
		if err := s.store.RemoveLinkedRestoreTimer(storeCtx, anchor); err != nil {
			return err
		}
	}
	if len(members) == 0 {
		return nil
	}
	return s.store.ForgetLinkedBan(storeCtx, anchor, members)
}
