package config

import (
	"os"
	"strconv"
	"time"
)

// Config 汇总服务运行所需的环境变量，并提供本地开发默认值。
type Config struct {
	Port                string
	DatabaseURL         string
	RedisAddr           string
	RedisPassword       string
	JWTSecret           string
	AccessTokenTTL      time.Duration
	RefreshTokenTTL     time.Duration
	RoomTokenTTL        time.Duration
	LiveKitURL          string
	LiveKitAPIKey       string
	LiveKitAPISecret    string
	RoomMaxParticipants int
}

func Load() Config {
	return Config{
		Port:                getEnv("PORT", "8080"),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://speakwhat:speakwhat@localhost:5432/speakwhat?sslmode=disable"),
		RedisAddr:           getEnv("REDIS_ADDR", "localhost:16379"),
		RedisPassword:       getEnv("REDIS_PASSWORD", ""),
		JWTSecret:           getEnv("JWT_SECRET", "dev-secret-change-me"),
		AccessTokenTTL:      getDuration("ACCESS_TOKEN_TTL", time.Hour),
		RefreshTokenTTL:     getDuration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
		RoomTokenTTL:        getDuration("ROOM_TOKEN_TTL", 12*time.Hour),
		LiveKitURL:          getEnv("LIVEKIT_URL", "ws://localhost:7880"),
		LiveKitAPIKey:       getEnv("LIVEKIT_API_KEY", "devkey"),
		LiveKitAPISecret:    getEnv("LIVEKIT_API_SECRET", "devsecret"),
		RoomMaxParticipants: getInt("ROOM_MAX_PARTICIPANTS", 10),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}
