package cache

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestCache_LinkedBanMembership(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	for _, id := range []int64{2, 1, 3} {
		if err := c.TrackLinkedBan(ctx, 2, id); err != nil {
			t.Fatal(err)
		}
	}
	if anchor, err := c.LinkedBanGroup(ctx, 3); err != nil || anchor != 2 {
		t.Fatalf("anchor = %d, err = %v", anchor, err)
	}
	members, err := c.LinkedBanMembers(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(members)
	if !slices.Equal(members, []int64{1, 2, 3}) {
		t.Fatalf("members = %v", members)
	}
	if err := c.ForgetLinkedBan(ctx, 2, members); err != nil {
		t.Fatal(err)
	}
	if anchor, err := c.LinkedBanGroup(ctx, 3); err != nil || anchor != 0 {
		t.Fatalf("anchor after restore = %d, err = %v", anchor, err)
	}
	if members, err := c.LinkedBanMembers(ctx, 2); err != nil || len(members) != 0 {
		t.Fatalf("members after restore = %v, err = %v", members, err)
	}
}

func TestCache_IndividualBanDoesNotReplaceLinkedTimer(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	const anchor = 11
	if err := c.StartLinkedBan(ctx, anchor, anchor, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if err := c.TrackLinkedBan(ctx, anchor, 12); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveRestoreTimer(ctx, anchor); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRestoreTimer(ctx, anchor, -time.Second); err != nil {
		t.Fatal(err)
	}
	members, err := c.LinkedBanMembers(ctx, anchor)
	if err != nil || !slices.Equal(members, []int64{12}) {
		t.Fatalf("members = %v, error: %v", members, err)
	}
	expired, lease, err := c.ClaimExpiredRestoreTimers(ctx)
	slices.Sort(expired)
	if err != nil || !slices.Equal(expired, []string{"11", "linked:11"}) {
		t.Fatalf("timers = %v, error: %v", expired, err)
	}
	if err := c.CompleteRestore(ctx, "11", lease); err != nil {
		t.Fatal(err)
	}
	if held, err := c.RestoreLeaseHeld(ctx, "linked:11", lease); !held || err != nil {
		t.Fatalf("completing individual timer changed group lease: %v, error: %v", held, err)
	}
}

func TestCache_TransferMemberToNewBan(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	oldGroup, err := c.NextLinkedBanID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.StartLinkedBan(ctx, oldGroup, 11, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if err := c.TrackLinkedBan(ctx, oldGroup, 12); err != nil {
		t.Fatal(err)
	}
	newGroup, err := c.NextLinkedBanID(ctx)
	if err != nil || newGroup >= 0 || newGroup == oldGroup {
		t.Fatalf("new group ID = %d, old group ID = %d, error: %v", newGroup, oldGroup, err)
	}
	if err := c.StartLinkedBan(ctx, newGroup, 11, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	members, err := c.LinkedBanMembers(ctx, oldGroup)
	if err != nil || !slices.Equal(members, []int64{12}) {
		t.Fatalf("previous group after transfer = %v, error: %v", members, err)
	}
	if err := c.TrackLinkedBan(ctx, newGroup, 12); err != nil {
		t.Fatal(err)
	}
	if err := c.ForgetLinkedBan(ctx, oldGroup, []int64{11, 12}); err != nil {
		t.Fatal(err)
	}
	if owner, err := c.LinkedBanGroup(ctx, 11); err != nil || owner != newGroup {
		t.Fatalf("old group cleanup changed new owner: %d, error: %v", owner, err)
	}
	expired, _, err := c.ClaimExpiredRestoreTimers(ctx)
	if err != nil || !slices.Equal(expired, []string{"linked:" + formatUserID(newGroup)}) {
		t.Fatalf("remaining timers = %v, error: %v", expired, err)
	}
}

func TestCache_MigrateLegacyLinkedRestoreTimers(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	due := float64(time.Now().Add(-time.Second).Unix())
	if err := c.client.ZAdd(ctx, keyRestoreQ, redis.Z{Score: due, Member: "11"}, redis.Z{Score: due, Member: "12"}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.client.HSet(ctx, keyLinkedBanAnchors, "11", "11", "12", "11").Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.client.Set(ctx, prefixRestoreAttempts+"11", "2", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := c.MigrateLinkedRestoreTimers(ctx); err != nil {
			t.Fatal(err)
		}
	}
	expired, _, err := c.ClaimExpiredRestoreTimers(ctx)
	slices.Sort(expired)
	if err != nil || !slices.Equal(expired, []string{"12", "linked:11"}) {
		t.Fatalf("migrated timers = %v, error: %v", expired, err)
	}
	if attempts, err := c.client.Get(ctx, prefixRestoreAttempts+"linked:11").Int(); err != nil || attempts != 2 {
		t.Fatalf("migrated attempts = %d, error: %v", attempts, err)
	}
}
