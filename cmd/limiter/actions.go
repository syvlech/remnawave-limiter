package main

import (
	"context"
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
	return func(ctx context.Context, a telegram.Action) error {
		switch a.Name {
		case "drop":
			return panel.DropConnections(ctx, []int64{a.UserID})

		case "disable", "disable_temp":
			current := cfg.Load()
			var duration time.Duration
			if a.Name == "disable_temp" {
				minutes := buttonMinutes(a, current.AutoDisableDuration)
				if minutes <= 0 {
					return fmt.Errorf(i18n.T("error.action.disable_duration"), telegram.ErrStaleAction)
				}
				duration = time.Duration(minutes) * time.Minute
			}
			if bans != nil && current.LinkedSubscriptions && len(current.LinkedSubscriptionSuffixes) > 0 {
				unlock, err := bans.Lock(ctx)
				if err != nil {
					return err
				}
				defer unlock()
				_, err = bans.Disable(ctx, a.UserID, current.LinkedSubscriptionSuffixes, duration, false)
				return err
			}
			if duration == 0 {
				if err := panel.DisableUser(ctx, a.UserID); err != nil && !api.IsAlreadyDisabled(err) {
					return err
				}
				return store.RemoveRestoreTimer(ctx, a.UserID)
			}
			disabledNow := true
			if err := panel.DisableUser(ctx, a.UserID); err != nil {
				if !api.IsAlreadyDisabled(err) {
					return err
				}
				disabledNow = false
			}
			storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), actionStoreTimeout)
			defer cancel()
			if err := store.SetRestoreTimer(storeCtx, a.UserID, duration); err != nil {
				logger.WithError(err).WithField("userID", a.UserID).Error(i18n.T("log.restore_timer_failed"))
				if disabledNow && panel.EnableUser(storeCtx, a.UserID) == nil {
					return fmt.Errorf(i18n.T("error.action.timer_rolled_back"), err)
				}
				return fmt.Errorf(i18n.T("error.action.timer_missing"), err)
			}
			return nil

		case "enable":
			if bans != nil {
				unlock, err := bans.Lock(ctx)
				if err != nil {
					return err
				}
				defer unlock()
				return bans.Enable(ctx, a.UserID, true)
			}
			if err := panel.EnableUser(ctx, a.UserID); err != nil && !api.IsAlreadyEnabled(err) {
				return err
			}
			return store.RemoveRestoreTimer(ctx, a.UserID)

		case "ignore":
			return store.AddToWhitelist(ctx, a.UserID)

		case "ignore_temp":
			minutes := buttonMinutes(a, cfg.Load().IgnoreDuration)
			if minutes <= 0 {
				return fmt.Errorf(i18n.T("error.action.ignore_duration"), telegram.ErrStaleAction)
			}
			return store.AddToWhitelistTemp(ctx, a.UserID, time.Duration(minutes)*time.Minute)

		case telegram.ActionTrafficRestore:
			return restoreTraffic(ctx, panel, store, a.UserID)
		}
		return fmt.Errorf(i18n.T("error.action.unknown"), a.Name, telegram.ErrStaleAction)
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
