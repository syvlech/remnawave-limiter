package linkedban

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/remnawave/limiter/internal/api"
	"github.com/remnawave/limiter/internal/config"
)

type memoryStore struct {
	anchors      map[int64]int64
	timers       map[int64]time.Duration
	linkedTimers map[int64]time.Duration
	timerErr     error
}

func (s *memoryStore) LinkedBanAnchor(_ context.Context, id int64) (int64, error) {
	return s.anchors[id], nil
}

func (s *memoryStore) LinkedBanMembers(_ context.Context, anchor int64) ([]int64, error) {
	var ids []int64
	for id, owner := range s.anchors {
		if owner == anchor {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (s *memoryStore) TrackLinkedBan(_ context.Context, anchor, id int64) error {
	s.anchors[id] = anchor
	return nil
}

func (s *memoryStore) ForgetLinkedBan(_ context.Context, _ int64, ids []int64) error {
	for _, id := range ids {
		delete(s.anchors, id)
	}
	return nil
}

func (s *memoryStore) SetRestoreTimer(_ context.Context, id int64, duration time.Duration) error {
	if s.timerErr != nil {
		return s.timerErr
	}
	s.timers[id] = duration
	delete(s.anchors, id)
	return nil
}

func (s *memoryStore) RemoveRestoreTimer(_ context.Context, id int64) error {
	delete(s.timers, id)
	delete(s.anchors, id)
	return nil
}

func (s *memoryStore) StartLinkedBan(ctx context.Context, anchor, userID int64, duration time.Duration) error {
	if s.timerErr != nil {
		return s.timerErr
	}
	_ = s.TrackLinkedBan(ctx, anchor, userID)
	if duration > 0 {
		s.linkedTimers[anchor] = duration
	} else {
		delete(s.linkedTimers, anchor)
	}
	return nil
}

func (s *memoryStore) RemoveLinkedRestoreTimer(_ context.Context, anchor int64) error {
	delete(s.linkedTimers, anchor)
	return nil
}

type testPanel struct {
	mu       sync.Mutex
	users    map[int64]api.UserData
	failPath string
}

func (p *testPanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.URL.Path == p.failPath {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	path := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/users/"), "/")
	if r.Method == http.MethodGet && len(path) == 2 && path[0] == "by-username" {
		for _, user := range p.users {
			if user.Username == path[1] {
				_ = json.NewEncoder(w).Encode(api.UserResponse{Response: user})
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	id, _ := strconv.ParseInt(path[0], 10, 64)
	user, ok := p.users[id]
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch {
	case r.Method == http.MethodGet && len(path) == 1:
		_ = json.NewEncoder(w).Encode(api.UserResponse{Response: user})
	case r.Method == http.MethodPost && len(path) == 3 && path[1] == "actions":
		switch path[2] {
		case "disable":
			if user.Status == "DISABLED" {
				http.Error(w, `{"errorCode":"A029"}`, http.StatusBadRequest)
				return
			}
			user.Status = "DISABLED"
		case "enable":
			user.Status = "ACTIVE"
		default:
			http.NotFound(w, r)
			return
		}
		p.users[id] = user
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (p *testPanel) checkStatus(t *testing.T, status string, ids ...int64) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		if got := p.users[id].Status; got != status {
			t.Errorf("user %d has status %q, want %q", id, got, status)
		}
	}
}

func setup(t *testing.T, failPath string) (*Service, *testPanel, *memoryStore) {
	t.Helper()
	panel := &testPanel{failPath: failPath, users: map[int64]api.UserData{
		1: {ID: 1, Username: "tg_12345678", Status: "ACTIVE"},
		2: {ID: 2, Username: "tg_12345678_addsub", Status: "ACTIVE"},
		3: {ID: 3, Username: "tg_12345678_pro", Status: "ACTIVE"},
		4: {ID: 4, Username: "tg_12345678_already", Status: "DISABLED"},
		5: {ID: 5, Username: "tg_123456789_pro", Status: "ACTIVE"},
	}}
	server := httptest.NewServer(panel)
	t.Cleanup(server.Close)
	state := &memoryStore{
		anchors: make(map[int64]int64), timers: make(map[int64]time.Duration),
		linkedTimers: make(map[int64]time.Duration),
	}
	return New(api.NewClient(server.URL, "test"), state), panel, state
}

func TestDisableFromAnySubscription(t *testing.T) {
	for _, trigger := range []int64{1, 2, 3} {
		t.Run(strconv.FormatInt(trigger, 10), func(t *testing.T) {
			ctx := context.Background()
			service, panel, state := setup(t, "")
			cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro", "_already", "_missing", "_pro"}}
			want := []string{"tg_12345678", "tg_12345678_addsub", "tg_12345678_pro", "tg_12345678_already"}
			want = slices.Delete(want, int(trigger)-1, int(trigger))
			preview, err := service.RelatedUsernames(ctx, trigger, cfg)
			if err != nil || !slices.Equal(preview, want) {
				t.Fatalf("preview = %v, want %v, error: %v", preview, want, err)
			}
			result, err := service.Disable(ctx, trigger, cfg, time.Minute, true)
			if err != nil || !result.Applied || result.Partial || result.RestoreAnchor != trigger || !slices.Equal(result.RelatedUsernames, preview) {
				t.Fatalf("disable: %+v, error: %v", result, err)
			}
			panel.checkStatus(t, "DISABLED", 1, 2, 3, 4)
			panel.checkStatus(t, "ACTIVE", 5)
			if len(state.linkedTimers) != 1 || state.linkedTimers[trigger] != time.Minute || len(state.anchors) != 3 {
				t.Fatalf("timers=%v, anchors=%v", state.linkedTimers, state.anchors)
			}
			if err := service.RestoreGroup(ctx, trigger, false); err != nil {
				t.Fatal(err)
			}
			panel.checkStatus(t, "ACTIVE", 1, 2, 3)
			panel.checkStatus(t, "DISABLED", 4)
			if len(state.anchors) != 0 {
				t.Fatalf("restored group still tracked: %v", state.anchors)
			}
		})
	}
}

func TestManualActionsUseExistingGroup(t *testing.T) {
	ctx := context.Background()
	service, panel, state := setup(t, "")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	if _, err := service.Disable(ctx, 2, cfg, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "DISABLED", 1, 2, 3)
	result, err := service.Disable(ctx, 3, cfg, 0, false)
	if err != nil || result.RestoreAnchor != 2 {
		t.Fatalf("permanent group ban: %+v, %v", result, err)
	}
	if len(state.linkedTimers) != 0 {
		t.Fatalf("permanent group ban left timers: %v", state.linkedTimers)
	}
	if err := service.RestoreGroup(ctx, result.RestoreAnchor, true); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "ACTIVE", 1, 2, 3)
	panel.checkStatus(t, "DISABLED", 4)
}

func TestPartialGroupBanCanBeRetried(t *testing.T) {
	ctx := context.Background()
	service, panel, state := setup(t, "/api/users/2/actions/disable")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	if result, err := service.Disable(ctx, 1, cfg, time.Minute, false); !result.Applied || !result.Partial || err == nil {
		t.Fatalf("expected partial ban: %+v, error: %v", result, err)
	}
	panel.checkStatus(t, "DISABLED", 1, 3)
	panel.checkStatus(t, "ACTIVE", 2)
	if _, tracked := state.anchors[2]; tracked {
		t.Fatal("panel rejected this user's disable request")
	}
	panel.mu.Lock()
	panel.failPath = ""
	panel.mu.Unlock()
	if _, err := service.Disable(ctx, 1, cfg, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "DISABLED", 1, 2, 3)
	if err := service.RestoreGroup(ctx, 1, true); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "ACTIVE", 1, 2, 3)
	if len(state.anchors) != 0 || len(state.linkedTimers) != 0 {
		t.Fatalf("manual restore left state: %v %v", state.anchors, state.linkedTimers)
	}
}

func TestFailedTimerRollsBackBeforeDisablingOtherSubscriptions(t *testing.T) {
	service, panel, state := setup(t, "")
	state.timerErr = errors.New("Redis unavailable")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	if result, err := service.Disable(context.Background(), 2, cfg, time.Minute, false); result.Applied || !errors.Is(err, state.timerErr) {
		t.Fatalf("disable with failed timer: %+v, error: %v", result, err)
	}
	panel.checkStatus(t, "ACTIVE", 1, 2, 3)
	if len(state.anchors) != 0 {
		t.Fatalf("rollback left group: %v", state.anchors)
	}
}

func TestRestoreRetriesUsingStoredGroup(t *testing.T) {
	ctx := context.Background()
	service, panel, state := setup(t, "")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	if _, err := service.Disable(ctx, 2, cfg, time.Minute, true); err != nil {
		t.Fatal(err)
	}
	panel.mu.Lock()
	panel.failPath = "/api/users/2/actions/enable"
	panel.mu.Unlock()
	if err := service.RestoreGroup(ctx, 2, false); err == nil {
		t.Fatal("expected a restore error")
	}
	panel.checkStatus(t, "ACTIVE", 1, 3)
	panel.checkStatus(t, "DISABLED", 2)
	if len(state.anchors) != 3 {
		t.Fatalf("group lost before retry: %v", state.anchors)
	}

	panel.mu.Lock()
	panel.failPath = ""
	panel.mu.Unlock()
	restarted := New(service.panel, state)
	if err := restarted.RestoreGroup(ctx, 2, false); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "ACTIVE", 1, 2, 3)
	if len(state.anchors) != 0 {
		t.Fatalf("group still tracked: %v", state.anchors)
	}
}

func TestMatchingTelegramIDFiltersPreviewAndBan(t *testing.T) {
	ctx := context.Background()
	service, panel, _ := setup(t, "")
	owner, other := int64(42), int64(43)
	panel.mu.Lock()
	for id, telegramID := range map[int64]*int64{1: &owner, 2: &owner, 3: &other} {
		user := panel.users[id]
		user.TelegramID = telegramID
		panel.users[id] = user
	}
	panel.users[6] = api.UserData{ID: 6, Username: "tg_12345678_extra", Status: "ACTIVE"}
	panel.mu.Unlock()
	cfg := &config.Config{
		LinkedSubscriptionSuffixes:         []string{"_addsub", "_pro", "_extra"},
		LinkedSubscriptionsMatchTelegramID: true,
	}
	preview, err := service.RelatedUsernames(ctx, 2, cfg)
	if err != nil || !slices.Equal(preview, []string{"tg_12345678"}) {
		t.Fatalf("preview = %v, error: %v", preview, err)
	}
	result, err := service.Disable(ctx, 2, cfg, time.Minute, true)
	if err != nil || result.RestoreAnchor != 2 || !slices.Equal(result.RelatedUsernames, preview) {
		t.Fatalf("disable: %+v, error: %v", result, err)
	}
	panel.checkStatus(t, "DISABLED", 1, 2)
	panel.checkStatus(t, "ACTIVE", 3, 5, 6)
	result, err = service.Disable(ctx, 6, cfg, time.Minute, true)
	if err != nil || !result.Applied || result.RestoreAnchor != 0 || len(result.RelatedUsernames) != 0 {
		t.Fatalf("disable without Telegram ID: %+v, error: %v", result, err)
	}
}

func TestMatchingTelegramIDDoesNotRenewAnIncompatibleGroup(t *testing.T) {
	ctx := context.Background()
	service, panel, state := setup(t, "")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	if _, err := service.Disable(ctx, 1, cfg, time.Minute, false); err != nil {
		t.Fatal(err)
	}
	owner, other := int64(42), int64(43)
	panel.mu.Lock()
	for id, telegramID := range map[int64]*int64{1: &owner, 2: &owner, 3: &other} {
		user := panel.users[id]
		user.TelegramID = telegramID
		panel.users[id] = user
	}
	panel.mu.Unlock()
	cfg.LinkedSubscriptionsMatchTelegramID = true
	result, err := service.Disable(ctx, 1, cfg, 2*time.Minute, false)
	if err != nil || !result.Applied || !result.Partial || result.RestoreAnchor != 0 {
		t.Fatalf("disable: %+v, error: %v", result, err)
	}
	if state.anchors[1] != 0 || state.linkedTimers[1] != time.Minute || state.timers[1] != 2*time.Minute {
		t.Fatalf("anchors = %v, linked timers = %v, individual timers = %v", state.anchors, state.linkedTimers, state.timers)
	}
}

func TestGroupRestoreLeavesIndividualBanOnFormerAnchor(t *testing.T) {
	ctx := context.Background()
	service, panel, state := setup(t, "")
	cfg := &config.Config{LinkedSubscriptionSuffixes: []string{"_addsub", "_pro"}}
	result, err := service.Disable(ctx, 1, cfg, time.Minute, true)
	if err != nil || result.RestoreAnchor != 1 {
		t.Fatalf("disable: %+v, %v", result, err)
	}
	if err := state.SetRestoreTimer(ctx, 1, 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := service.RestoreGroup(ctx, result.RestoreAnchor, true); err != nil {
		t.Fatal(err)
	}
	panel.checkStatus(t, "DISABLED", 1)
	panel.checkStatus(t, "ACTIVE", 2, 3)
	if state.timers[1] != 2*time.Minute || len(state.linkedTimers) != 0 {
		t.Fatalf("group restore changed individual timer: %v, linked timers: %v", state.timers, state.linkedTimers)
	}
}
