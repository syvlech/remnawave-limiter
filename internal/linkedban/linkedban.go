package linkedban

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/remnawave/limiter/internal/api"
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

func (s *Service) relatedUsers(ctx context.Context, user *api.UserData, suffixes []string) ([]*api.UserData, error) {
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

func (s *Service) RelatedUsernames(ctx context.Context, userID int64, suffixes []string) ([]string, error) {
	user, err := s.getUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	related, err := s.relatedUsers(ctx, user, suffixes)
	return usernames(related), err
}

// Disable uses one timer for the group and records the accounts it needs to
// restore. Callers hold the lock until the panel and Redis operations finish.
func (s *Service) Disable(ctx context.Context, userID int64, suffixes []string, duration time.Duration, automatic bool) (BanResult, error) {
	user, err := s.getUser(ctx, userID)
	if err != nil {
		return BanResult{}, err
	}
	if automatic && user.Status == "DISABLED" {
		return BanResult{}, nil
	}

	related, lookupErr := s.relatedUsers(ctx, user, suffixes)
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
	trackSource := owner == 0 && (anchor != userID || len(peers) > 0)
	if trackSource {
		if err := s.store.TrackLinkedBan(storeCtx, anchor, userID); err != nil {
			return BanResult{}, errors.Join(err, s.rollback(ctx, userID, alreadyDisabled))
		}
	}
	if err := s.setTimer(storeCtx, anchor, duration); err != nil {
		rollbackErr := s.rollback(ctx, userID, alreadyDisabled)
		if trackSource && rollbackErr == nil {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
			defer cancel()
			rollbackErr = s.store.ForgetLinkedBan(cleanupCtx, anchor, []int64{userID})
		}
		return BanResult{}, errors.Join(err, rollbackErr)
	}

	errs := []error{lookupErr}
	for _, peer := range peers {
		if err := s.disablePeer(ctx, anchor, peer.id, peer.tracked); err != nil {
			errs = append(errs, fmt.Errorf("linked user %d: %w", peer.id, err))
		}
	}
	err = errors.Join(errs...)
	return BanResult{Applied: true, RelatedUsernames: usernames(related), Partial: partial || err != nil}, err
}

func (s *Service) setTimer(ctx context.Context, anchor int64, duration time.Duration) error {
	if duration > 0 {
		return s.store.SetRestoreTimer(ctx, anchor, duration)
	}
	return s.store.RemoveRestoreTimer(ctx, anchor)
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

// Enable restores a previously recorded group, even after suffixes change.
// Automatic restores already hold a lease on the anchor's timer.
func (s *Service) Enable(ctx context.Context, userID int64, manual bool) error {
	anchor, err := s.store.LinkedBanAnchor(ctx, userID)
	if err != nil {
		return err
	}
	switch {
	case anchor == 0:
		if err := s.panel.EnableUser(ctx, userID); err != nil && !api.IsAlreadyEnabled(err) {
			return err
		}
		if manual {
			return s.store.RemoveRestoreTimer(ctx, userID)
		}
		return nil
	case !manual && userID != anchor:
		// A timer left over from an older, individual ban cannot end a group ban.
		return nil
	}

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
		// Clear stale individual timers before removing the ownership records.
		for _, id := range members {
			if id == anchor {
				continue
			}
			if err := s.store.RemoveRestoreTimer(storeCtx, id); err != nil {
				return err
			}
		}
		if err := s.store.RemoveRestoreTimer(storeCtx, anchor); err != nil {
			return err
		}
	}
	return s.store.ForgetLinkedBan(storeCtx, anchor, members)
}
