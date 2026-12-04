package cache

import (
	"context"
	"slices"
	"testing"
)

func TestCache_LinkedBanMembership(t *testing.T) {
	c := setupTestCache(t)
	ctx := context.Background()
	for _, id := range []int64{2, 1, 3} {
		if err := c.TrackLinkedBan(ctx, 2, id); err != nil {
			t.Fatal(err)
		}
	}
	if anchor, err := c.LinkedBanAnchor(ctx, 3); err != nil || anchor != 2 {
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
	if anchor, err := c.LinkedBanAnchor(ctx, 3); err != nil || anchor != 0 {
		t.Fatalf("anchor after restore = %d, err = %v", anchor, err)
	}
	if members, err := c.LinkedBanMembers(ctx, 2); err != nil || len(members) != 0 {
		t.Fatalf("members after restore = %v, err = %v", members, err)
	}
}
