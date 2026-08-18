package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"mcp-rag/internal/agent"
)

type RedisConfig struct {
	Address  string
	Password string
	DB       int
	TTL      time.Duration
}

type RedisCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisCache(config RedisConfig) *RedisCache {
	ttl := config.TTL
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	return &RedisCache{
		client: redis.NewClient(&redis.Options{
			Addr:     config.Address,
			Password: config.Password,
			DB:       config.DB,
		}),
		ttl: ttl,
	}
}

func (c *RedisCache) Ping(ctx context.Context) error { return c.client.Ping(ctx).Err() }

func (c *RedisCache) LoadBookID(ctx context.Context, sessionID string) (string, bool, error) {
	value, err := c.client.Get(ctx, "mcp-rag:session:"+sessionID+":book").Result()
	if err == redis.Nil {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (c *RedisCache) SaveBookID(ctx context.Context, sessionID string, bookID string) error {
	return c.client.Set(ctx, "mcp-rag:session:"+sessionID+":book", bookID, c.ttl).Err()
}

func (c *RedisCache) GetSearch(ctx context.Context, bookID string, query string, topK int, model string) (agent.SearchResult, bool, error) {
	content, err := c.client.Get(ctx, searchKey(bookID, query, topK, model)).Bytes()
	if err == redis.Nil {
		return agent.SearchResult{}, false, nil
	}
	if err != nil {
		return agent.SearchResult{}, false, err
	}
	var result agent.SearchResult
	if err := json.Unmarshal(content, &result); err != nil {
		return agent.SearchResult{}, false, err
	}
	return result, true, nil
}

func (c *RedisCache) SetSearch(ctx context.Context, bookID string, query string, topK int, model string, result agent.SearchResult) error {
	content, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, searchKey(bookID, query, topK, model), content, c.ttl).Err()
}

func (c *RedisCache) DeleteBook(ctx context.Context, bookID string) error {
	pattern := "mcp-rag:search:" + bookID + ":*"
	var cursor uint64
	for {
		keys, next, err := c.client.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := c.client.Del(ctx, keys...).Err(); err != nil {
				return err
			}
		}
		cursor = next
		if cursor == 0 {
			return nil
		}
	}
}

func (c *RedisCache) Close() error { return c.client.Close() }

type FallbackSessionStore struct {
	Primary  agent.SessionStore
	Fallback agent.SessionStore
}

func (s FallbackSessionStore) LoadBookID(ctx context.Context, sessionID string) (string, bool, error) {
	bookID, found, err := s.Primary.LoadBookID(ctx, sessionID)
	if err == nil {
		return bookID, found, nil
	}
	return s.Fallback.LoadBookID(ctx, sessionID)
}

func (s FallbackSessionStore) SaveBookID(ctx context.Context, sessionID string, bookID string) error {
	if err := s.Fallback.SaveBookID(ctx, sessionID, bookID); err != nil {
		return err
	}
	_ = s.Primary.SaveBookID(ctx, sessionID, bookID)
	return nil
}

func searchKey(bookID string, query string, topK int, model string) string {
	payload := strings.Join([]string{strings.TrimSpace(query), strconv.Itoa(topK), model}, "\x00")
	sum := sha256.Sum256([]byte(payload))
	return "mcp-rag:search:" + bookID + ":" + hex.EncodeToString(sum[:])
}
