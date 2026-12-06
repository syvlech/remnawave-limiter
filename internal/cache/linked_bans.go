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
	keyLinkedBanSequence      = "linked-ban:sequence"
	prefixLinkedBanMembers    = "linked-ban:members:"
	keyLinkedRestoreQ         = "restore:linked-queue"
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

const detachLinkedBanLua = `
	local function detach(id, except)
		local group = redis.call('HGET', KEYS[2], id)
		if group and group ~= except then
			local members = ARGV[3] .. group
			redis.call('HDEL', KEYS[2], id)
			redis.call('SREM', members, id)
			if redis.call('SCARD', members) == 0 then
				redis.call('ZREM', KEYS[3], group)
				redis.call('DEL', ARGV[4] .. ARGV[5] .. group)
			end
		end
	end
`

var updateIndividualRestoreTimer = redis.NewScript(detachLinkedBanLua + `
	local id = ARGV[1]
	detach(id)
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

// Group IDs are negative to distinguish them from subscription IDs.
func (c *Cache) NextLinkedBanID(ctx context.Context) (int64, error) {
	return c.client.Decr(ctx, keyLinkedBanSequence).Result()
}

func (c *Cache) StartLinkedBan(ctx context.Context, groupID, userID int64, duration time.Duration) error {
	due := ""
	if duration > 0 {
		due = strconv.FormatInt(time.Now().Add(duration).Unix(), 10)
	}
	return c.trackLinkedBan(ctx, groupID, userID, due)
}

func (c *Cache) RemoveLinkedRestoreTimer(ctx context.Context, groupID int64) error {
	id := formatUserID(groupID)
	_, err := c.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.ZRem(ctx, keyLinkedRestoreQ, id)
		pipe.Del(ctx, prefixRestoreAttempts+linkedRestoreMemberPrefix+id)
		return nil
	})
	return err
}

func (c *Cache) LinkedBanMembers(ctx context.Context, groupID int64) ([]int64, error) {
	members, err := c.client.SMembers(ctx, prefixLinkedBanMembers+formatUserID(groupID)).Result()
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

func (c *Cache) TrackLinkedBan(ctx context.Context, groupID, userID int64) error {
	return c.trackLinkedBan(ctx, groupID, userID, "")
}

var attachLinkedBan = redis.NewScript(detachLinkedBanLua + `
	local id, group = ARGV[1], ARGV[2]
	detach(id, group)
	redis.call('HSET', KEYS[2], id, group)
	redis.call('SADD', ARGV[3] .. group, id)
	redis.call('ZREM', KEYS[1], id)
	redis.call('DEL', ARGV[4] .. id)
	if ARGV[6] ~= '' then
		redis.call('ZADD', KEYS[3], ARGV[6], group)
	end
	return 1
`)

func (c *Cache) trackLinkedBan(ctx context.Context, groupID, userID int64, due string) error {
	return attachLinkedBan.Run(ctx, c.client, []string{keyRestoreQ, keyLinkedBanAnchors, keyLinkedRestoreQ},
		formatUserID(userID), formatUserID(groupID), prefixLinkedBanMembers, prefixRestoreAttempts, linkedRestoreMemberPrefix, due).Err()
}

var forgetLinkedBan = redis.NewScript(`
	for i = 2, #ARGV do
		local id = ARGV[i]
		if redis.call('HGET', KEYS[1], id) == ARGV[1] then
			redis.call('HDEL', KEYS[1], id)
		end
		redis.call('SREM', KEYS[2], id)
	end
	return 1
`)

func (c *Cache) ForgetLinkedBan(ctx context.Context, groupID int64, userIDs []int64) error {
	group := formatUserID(groupID)
	args := make([]any, 1, len(userIDs)+1)
	args[0] = group
	for _, id := range userIDs {
		args = append(args, formatUserID(id))
	}
	return forgetLinkedBan.Run(ctx, c.client, []string{keyLinkedBanAnchors, prefixLinkedBanMembers + group}, args...).Err()
}
