package cache

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestCache_LinkedBanMembership(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	const groupID = -1
	for _, id := range []int64{2, 1, 3} {
		if err := c.TrackLinkedBan(ctx, groupID, id); err != nil {
			t.Fatal(err)
		}
	}
	if owner, err := c.client.HGet(ctx, keyLinkedBanAnchors, "3").Int64(); err != nil || owner != groupID {
		t.Fatalf("group = %d, err = %v", owner, err)
	}
	members, err := c.LinkedBanMembers(ctx, groupID)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(members)
	if !slices.Equal(members, []int64{1, 2, 3}) {
		t.Fatalf("members = %v", members)
	}
	if err := c.ForgetLinkedBan(ctx, groupID, members); err != nil {
		t.Fatal(err)
	}
	if tracked, err := c.client.HExists(ctx, keyLinkedBanAnchors, "3").Result(); err != nil || tracked {
		t.Fatalf("tracked after restore = %t, err = %v", tracked, err)
	}
	if members, err := c.LinkedBanMembers(ctx, groupID); err != nil || len(members) != 0 {
		t.Fatalf("members after restore = %v, err = %v", members, err)
	}
}

func TestCache_IndividualBanDoesNotReplaceLinkedTimer(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	const userID, groupID = 11, -1
	if err := c.StartLinkedBan(ctx, groupID, userID, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if err := c.TrackLinkedBan(ctx, groupID, 12); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveRestoreTimer(ctx, userID); err != nil {
		t.Fatal(err)
	}
	if err := c.SetRestoreTimer(ctx, userID, -time.Second); err != nil {
		t.Fatal(err)
	}
	members, err := c.LinkedBanMembers(ctx, groupID)
	if err != nil || !slices.Equal(members, []int64{12}) {
		t.Fatalf("members = %v, error: %v", members, err)
	}
	expired, lease, err := c.ClaimExpiredRestoreTimers(ctx)
	slices.Sort(expired)
	if err != nil || !slices.Equal(expired, []string{"11", "linked:-1"}) {
		t.Fatalf("timers = %v, error: %v", expired, err)
	}
	if err := c.CompleteRestore(ctx, "11", lease); err != nil {
		t.Fatal(err)
	}
	if held, err := c.RestoreLeaseHeld(ctx, "linked:-1", lease); !held || err != nil {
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
	if owner, err := c.client.HGet(ctx, keyLinkedBanAnchors, "11").Int64(); err != nil || owner != newGroup {
		t.Fatalf("old group cleanup changed new owner: %d, error: %v", owner, err)
	}
	expired, _, err := c.ClaimExpiredRestoreTimers(ctx)
	if err != nil || !slices.Equal(expired, []string{"linked:" + formatUserID(newGroup)}) {
		t.Fatalf("remaining timers = %v, error: %v", expired, err)
	}
}
