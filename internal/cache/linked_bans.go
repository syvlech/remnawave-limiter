package cache

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	keyLinkedBanAnchors       = "linked-ban:anchors"
	prefixLinkedBanMembers    = "linked-ban:members:"
	keyLinkedRestoreQ         = "restore:linked-queue"
	keyLinkedRestoreMigrated  = "restore:linked-queue-migrated"
	linkedRestoreMemberPrefix = "linked:"
)

func ParseRestoreTarget(member string) (int64, bool, error) {
	raw, linked := strings.CutPrefix(member, linkedRestoreMemberPrefix)
	id, err := strconv.ParseInt(raw, 10, 64)
	return id, linked, err
}

func restoreQueueMember(member string) (string, string) {
	if id, linked := strings.CutPrefix(member, linkedRestoreMemberPrefix); linked {
		return keyLinkedRestoreQ, id
	}
	return keyRestoreQ, member
}

var migrateLinkedRestoreTimers = redis.NewScript(`
	if redis.call('EXISTS', KEYS[4]) == 1 then
		return
	end
	for _, id in ipairs(redis.call('ZRANGE', KEYS[1], 0, -1)) do
		if redis.call('HGET', KEYS[3], id) == id then
			local due = redis.call('ZSCORE', KEYS[1], id)
			redis.call('ZADD', KEYS[2], 'NX', due, id)
			redis.call('ZREM', KEYS[1], id)
			local oldAttempts = ARGV[1] .. id
			local newAttempts = ARGV[1] .. ARGV[2] .. id
			if redis.call('EXISTS', oldAttempts) == 1 then
				if redis.call('RENAMENX', oldAttempts, newAttempts) == 0 then
					redis.call('DEL', oldAttempts)
				end
			end
		end
	end
	redis.call('SET', KEYS[4], '1')
	return 1
`)

func (c *Cache) MigrateLinkedRestoreTimers(ctx context.Context) error {
	err := migrateLinkedRestoreTimers.Run(ctx, c.client, []string{
		keyRestoreQ, keyLinkedRestoreQ, keyLinkedBanAnchors, keyLinkedRestoreMigrated,
	}, prefixRestoreAttempts, linkedRestoreMemberPrefix).Err()
	if err == redis.Nil {
		return nil
	}
	return err
}

var updateIndividualRestoreTimer = redis.NewScript(`
	local id = ARGV[1]
	local anchor = redis.call('HGET', KEYS[2], id)
	if anchor then
		local members = ARGV[3] .. anchor
		redis.call('HDEL', KEYS[2], id)
		redis.call('SREM', members, id)
		if redis.call('SCARD', members) == 0 then
			redis.call('ZREM', KEYS[3], anchor)
			redis.call('DEL', ARGV[4] .. ARGV[5] .. anchor)
		end
	end
	redis.call('DEL', ARGV[4] .. id)
	if ARGV[2] == '' then
		redis.call('ZREM', KEYS[1], id)
	else
		redis.call('ZADD', KEYS[1], ARGV[2], id)
	end
	return 1
`)

func (c *Cache) updateIndividualRestoreTimer(ctx context.Context, userID int64, due string) error {
	return updateIndividualRestoreTimer.Run(ctx, c.client, []string{keyRestoreQ, keyLinkedBanAnchors, keyLinkedRestoreQ},
		formatUserID(userID), due, prefixLinkedBanMembers, prefixRestoreAttempts, linkedRestoreMemberPrefix).Err()
}

func (c *Cache) StartLinkedBan(ctx context.Context, anchor, userID int64, duration time.Duration) error {
	id := formatUserID(anchor)
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		trackLinkedBan(ctx, pipe, anchor, userID)
		if duration > 0 {
			pipe.ZAdd(ctx, keyLinkedRestoreQ, redis.Z{Score: float64(time.Now().Add(duration).Unix()), Member: id})
		} else {
			pipe.ZRem(ctx, keyLinkedRestoreQ, id)
			pipe.Del(ctx, prefixRestoreAttempts+linkedRestoreMemberPrefix+id)
		}
		return nil
	})
	return err
}

func (c *Cache) RemoveLinkedRestoreTimer(ctx context.Context, anchor int64) error {
	id := formatUserID(anchor)
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.ZRem(ctx, keyLinkedRestoreQ, id)
		pipe.Del(ctx, prefixRestoreAttempts+linkedRestoreMemberPrefix+id)
		return nil
	})
	return err
}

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
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		trackLinkedBan(ctx, pipe, anchor, userID)
		return nil
	})
	return err
}

func trackLinkedBan(ctx context.Context, pipe redis.Pipeliner, anchor, userID int64) {
	id, group := formatUserID(userID), formatUserID(anchor)
	pipe.HSet(ctx, keyLinkedBanAnchors, id, group)
	pipe.SAdd(ctx, prefixLinkedBanMembers+group, id)
	pipe.ZRem(ctx, keyRestoreQ, id)
	pipe.Del(ctx, prefixRestoreAttempts+id)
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
