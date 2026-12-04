package cache

import (
	"context"
	"fmt"
	"strconv"

	"github.com/redis/go-redis/v9"
)

const (
	keyLinkedBanAnchors    = "linked-ban:anchors"
	prefixLinkedBanMembers = "linked-ban:members:"
)

func (c *Cache) LinkedBanAnchor(ctx context.Context, userID int64) (int64, error) {
	anchor, err := c.client.HGet(ctx, keyLinkedBanAnchors, formatUserID(userID)).Int64()
	if err == redis.Nil {
		return 0, nil
	}
	return anchor, err
}

func (c *Cache) LinkedBanMembers(ctx context.Context, anchor int64) ([]int64, error) {
	members, err := c.client.SMembers(ctx, prefixLinkedBanMembers+formatUserID(anchor)).Result()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members))
	for _, member := range members {
		id, err := strconv.ParseInt(member, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid linked ban member %q: %w", member, err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (c *Cache) TrackLinkedBan(ctx context.Context, anchor, userID int64) error {
	id := formatUserID(userID)
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.HSet(ctx, keyLinkedBanAnchors, id, formatUserID(anchor))
		pipe.SAdd(ctx, prefixLinkedBanMembers+formatUserID(anchor), id)
		return nil
	})
	return err
}

func (c *Cache) ForgetLinkedBan(ctx context.Context, anchor int64, userIDs []int64) error {
	ids := make([]string, len(userIDs))
	for i, id := range userIDs {
		ids[i] = formatUserID(id)
	}
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.HDel(ctx, keyLinkedBanAnchors, ids...)
		pipe.SRem(ctx, prefixLinkedBanMembers+formatUserID(anchor), ids)
		return nil
	})
	return err
}
