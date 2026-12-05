package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/remnawave/limiter/internal/api"
	"github.com/remnawave/limiter/internal/cache"
	"github.com/remnawave/limiter/internal/config"
	"github.com/remnawave/limiter/internal/i18n"
	"github.com/remnawave/limiter/internal/linkedban"
	"github.com/remnawave/limiter/internal/telegram"
)

type userActions interface {
	DisableUser(ctx context.Context, userID int64) error
	EnableUser(ctx context.Context, userID int64) error
	DropConnections(ctx context.Context, userIDs []int64) error
	GetUserByID(ctx context.Context, userID int64) (*api.UserData, error)
	SetTrafficLimit(ctx context.Context, userID int64, limitBytes int64, activate bool) error
}

type actionStore interface {
	SetRestoreTimer(ctx context.Context, userID int64, duration time.Duration) error
	RemoveRestoreTimer(ctx context.Context, userID int64) error
	AddToWhitelist(ctx context.Context, userID int64) error
	AddToWhitelistTemp(ctx context.Context, userID int64, ttl time.Duration) error
	GetTrafficCut(ctx context.Context, userID int64) (*cache.TrafficCut, error)
	DeleteTrafficCut(ctx context.Context, userID int64) error
}

const actionStoreTimeout = 10 * time.Second

func newActionHandler(panel userActions, store actionStore, cfg *config.Provider, logger *logrus.Logger, bans *linkedban.Service) telegram.ActionHandler {
	return func(ctx context.Context, a telegram.Action) (int64, error) {
		switch a.Name {
		case "drop":
			return 0, panel.DropConnections(ctx, []int64{a.UserID})

		case "disable", "disable_temp":
			current := cfg.Load()
			var duration time.Duration
			if a.Name == "disable_temp" {
				minutes := buttonMinutes(a, current.AutoDisableDuration)
				if minutes <= 0 {
					return 0, fmt.Errorf(i18n.T("error.action.disable_duration"), telegram.ErrStaleAction)
				}
				duration = time.Duration(minutes) * time.Minute
			}
			if bans != nil {
				unlock, err := bans.Lock(ctx)
				if err != nil {
					return 0, err
				}
				defer unlock()
				if current.LinkedSubscriptions && len(current.LinkedSubscriptionSuffixes) > 0 {
					result, err := bans.Disable(ctx, a.UserID, current, duration, false)
					if err == nil && !result.Applied {
						return 0, telegram.ErrStaleAction
					}
					return result.RestoreGroupID, err
				}
			}
			if duration == 0 {
				if err := panel.DisableUser(ctx, a.UserID); err != nil && !api.IsAlreadyDisabled(err) {
					return 0, err
				}
				return 0, store.RemoveRestoreTimer(ctx, a.UserID)
			}
			disabledNow := true
			if err := panel.DisableUser(ctx, a.UserID); err != nil {
				if !api.IsAlreadyDisabled(err) {
					return 0, err
				}
				disabledNow = false
			}
			storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionStoreTimeout)
			defer cancel()
			if err := store.SetRestoreTimer(storeCtx, a.UserID, duration); err != nil {
				logger.WithError(err).WithField("userID", a.UserID).Error(i18n.T("log.restore_timer_failed"))
				if disabledNow && panel.EnableUser(storeCtx, a.UserID) == nil {
					return 0, fmt.Errorf(i18n.T("error.action.timer_rolled_back"), err)
				}
				return 0, fmt.Errorf(i18n.T("error.action.timer_missing"), err)
			}
			return 0, nil

		case "enable", "enable_single", "enable_linked":
			if bans != nil {
				unlock, err := bans.Lock(ctx)
				if err != nil {
					return 0, err
				}
				defer unlock()
				if a.Name == "enable_linked" {
					err := bans.RestoreGroup(ctx, a.UserID, true)
					if errors.Is(err, linkedban.ErrGroupNotFound) {
						return 0, telegram.ErrStaleAction
					}
					return 0, err
				}
				// Old messages carried only the user ID. Respect the current
				// switch for these messages. New buttons carry their scope.
				if a.Name == "enable" && cfg.Load().LinkedSubscriptions {
					groupID, err := bans.GroupOf(ctx, a.UserID)
					if err != nil {
						return 0, err
					}
					if groupID < 0 {
						return 0, telegram.ErrStaleAction
					}
					if groupID > 0 {
						return 0, bans.RestoreGroup(ctx, groupID, true)
					}
				}
			} else if a.Name == "enable_linked" {
				return 0, telegram.ErrStaleAction
			}
			if err := panel.EnableUser(ctx, a.UserID); err != nil && !api.IsAlreadyEnabled(err) {
				return 0, err
			}
			return 0, store.RemoveRestoreTimer(ctx, a.UserID)

		case "ignore":
			return 0, store.AddToWhitelist(ctx, a.UserID)

		case "ignore_temp":
			minutes := buttonMinutes(a, cfg.Load().IgnoreDuration)
			if minutes <= 0 {
				return 0, fmt.Errorf(i18n.T("error.action.ignore_duration"), telegram.ErrStaleAction)
			}
			return 0, store.AddToWhitelistTemp(ctx, a.UserID, time.Duration(minutes)*time.Minute)

		case telegram.ActionTrafficRestore:
			return 0, restoreTraffic(ctx, panel, store, a.UserID)
		}
		return 0, fmt.Errorf(i18n.T("error.action.unknown"), a.Name, telegram.ErrStaleAction)
	}
}

func buttonMinutes(a telegram.Action, current int) int {
	if a.Minutes > 0 {
		return a.Minutes
	}
	return current
}

func restoreTraffic(ctx context.Context, panel userActions, store actionStore, userID int64) error {
	cut, err := store.GetTrafficCut(ctx, userID)
	if err != nil {
		return err
	}
	if cut == nil {
		return fmt.Errorf(i18n.T("error.action.traffic_stale"), telegram.ErrStaleAction)
	}
	user, err := panel.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if int64(user.TrafficLimitBytes) != cut.Limit {
		if err := store.DeleteTrafficCut(ctx, userID); err != nil {
			return err
		}
		return fmt.Errorf(i18n.T("error.action.traffic_changed"), telegram.ErrStaleAction)
	}
	activate := user.Status == "LIMITED" && (cut.Previous == 0 || cut.Previous > user.UsedTraffic())
	if err := panel.SetTrafficLimit(ctx, userID, cut.Previous, activate); err != nil {
		return err
	}
	return store.DeleteTrafficCut(context.WithoutCancel(ctx), userID)
}
