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

var ErrGroupNotFound = errors.New("linked ban no longer exists")

type panel interface {
	GetUserByID(context.Context, int64) (*api.UserData, error)
	GetUserByUsername(context.Context, string) (*api.UserData, error)
	DisableUser(context.Context, int64) error
	EnableUser(context.Context, int64) error
}

type store interface {
	NextLinkedBanID(context.Context) (int64, error)
	LinkedBanGroup(context.Context, int64) (int64, error)
	LinkedBanMembers(context.Context, int64) ([]int64, error)
	TrackLinkedBan(ctx context.Context, groupID, userID int64) error
	ForgetLinkedBan(ctx context.Context, groupID int64, userIDs []int64) error
	SetRestoreTimer(context.Context, int64, time.Duration) error
	RemoveRestoreTimer(context.Context, int64) error
	StartLinkedBan(ctx context.Context, groupID, userID int64, duration time.Duration) error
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
	RestoreGroupID   int64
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
	var peers []int64
	for _, peer := range related {
		if peer.Status == "ACTIVE" {
			peers = append(peers, peer.ID)
		}
	}
	var groupID int64
	if len(peers) > 0 {
		groupID, err = s.store.NextLinkedBanID(ctx)
		if err != nil {
			return BanResult{}, err
		}
	}

	alreadyDisabled := user.Status == "DISABLED"
	if !alreadyDisabled {
		disableErr := s.panel.DisableUser(ctx, userID)
		alreadyDisabled = api.IsAlreadyDisabled(disableErr)
		if automatic && alreadyDisabled {
			return BanResult{}, nil
		}
		if disableErr != nil && !alreadyDisabled {
			return BanResult{}, disableErr
		}
	}

	result := BanResult{RelatedUsernames: usernames(related)}
	record := func(id int64) error {
		storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
		defer cancel()
		var err error
		switch {
		case groupID == 0:
			err = s.setIndividualTimer(storeCtx, id, duration)
		case result.RestoreGroupID == 0:
			err = s.store.StartLinkedBan(storeCtx, groupID, id, duration)
		default:
			err = s.store.TrackLinkedBan(storeCtx, groupID, id)
		}
		if err != nil {
			return errors.Join(err, s.rollback(ctx, id))
		}
		result.RestoreGroupID = groupID
		result.Applied = true
		return nil
	}
	if !alreadyDisabled {
		if err := record(userID); err != nil {
			return BanResult{}, err
		}
	}

	errs := []error{lookupErr}
	for _, id := range peers {
		if err := s.panel.DisableUser(ctx, id); err != nil {
			if !api.IsAlreadyDisabled(err) {
				errs = append(errs, fmt.Errorf("linked user %d: %w", id, err))
			}
			continue
		}
		if err := record(id); err != nil {
			errs = append(errs, fmt.Errorf("linked user %d: %w", id, err))
		}
	}
	err = errors.Join(errs...)
	result.Partial = err != nil
	return result, err
}

func (s *Service) setIndividualTimer(ctx context.Context, userID int64, duration time.Duration) error {
	if duration > 0 {
		return s.store.SetRestoreTimer(ctx, userID, duration)
	}
	return s.store.RemoveRestoreTimer(ctx, userID)
}

func (s *Service) rollback(ctx context.Context, userID int64) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	if err := s.panel.EnableUser(ctx, userID); err != nil && !api.IsAlreadyEnabled(err) {
		return fmt.Errorf("roll back ban for user %d: %w", userID, err)
	}
	return nil
}

func (s *Service) GroupOf(ctx context.Context, userID int64) (int64, error) {
	return s.store.LinkedBanGroup(ctx, userID)
}

func (s *Service) RestoreGroup(ctx context.Context, groupID int64, manual bool) error {
	members, err := s.store.LinkedBanMembers(ctx, groupID)
	if err != nil {
		return err
	}
	if len(members) == 0 {
		return ErrGroupNotFound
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
		if err := s.store.RemoveLinkedRestoreTimer(storeCtx, groupID); err != nil {
			return err
		}
	}
	return s.store.ForgetLinkedBan(storeCtx, groupID, members)
}
