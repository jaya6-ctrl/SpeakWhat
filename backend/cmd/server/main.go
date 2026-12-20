package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"speakwhat/internal/config"
	"speakwhat/internal/db"
	"speakwhat/internal/handlers"
	"speakwhat/internal/livekit"
	"speakwhat/internal/middleware"
)

func main() {
	cfg := config.Load()
	ctx := context.Background()

	pool, err := db.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	if err := db.RunMigrations(ctx, pool); err != nil {
		log.Fatalf("run migrations: %v", err)
	}

	rdb, err := db.NewRedis(ctx, cfg.RedisAddr, cfg.RedisPassword)
	if err != nil {
		log.Fatalf("connect redis: %v", err)
	}
	defer func() { _ = rdb.Close() }()

	roomService := livekit.NewRoomService(cfg.LiveKitURL, cfg.LiveKitAPIKey, cfg.LiveKitAPISecret)
	hub := handlers.NewHub(pool, rdb, cfg, roomService)
	authHandler := handlers.NewAuthHandler(pool, rdb, cfg)
	roomHandler := handlers.NewRoomHandler(pool, cfg, hub)
	social := handlers.NewSocialHandler(pool, rdb, cfg, hub)
	workerCtx, stopWorkers := context.WithCancel(ctx)
	defer stopWorkers()
	go hub.RunMediaCleanup(workerCtx)

	router := gin.New()
	// Room JWTs are passed in the WS query string; do not write them to access logs.
	router.Use(gin.LoggerWithConfig(gin.LoggerConfig{SkipPaths: []string{"/ws", "/ws/account"}}), gin.Recovery())
	router.Use(middleware.CORS())

	api := router.Group("/api")
	{
		api.POST("/auth/register", authHandler.Register)
		api.POST("/auth/login", authHandler.Login)
		api.POST("/auth/refresh", authHandler.Refresh)
		api.POST("/auth/logout", authHandler.Logout)

		authed := api.Group("", middleware.Auth(cfg.JWTSecret))
		{
			authed.POST("/rooms", roomHandler.Create)
			authed.POST("/rooms/join", roomHandler.Join)
			authed.GET("/rooms", roomHandler.List)
			authed.PATCH("/rooms/:id", roomHandler.Edit)
			authed.DELETE("/rooms/:id", roomHandler.Dissolve)
			authed.PUT("/rooms/:id/favorite", roomHandler.Favorite)
			authed.DELETE("/rooms/:id/favorite", roomHandler.Favorite)
			authed.GET("/me", social.Me)
			authed.PATCH("/me", social.UpdateMe)
			authed.GET("/users", social.SearchUsers)
			authed.GET("/users/:id", social.Profile)
			authed.GET("/friends", social.Contacts)
			authed.POST("/friends/:id/:action", social.FriendAction)
			authed.GET("/messages/:id", social.Messages)
			authed.POST("/messages/:id", social.SendMessage)
			authed.POST("/messages/:id/read", social.ReadMessages)
		}
	}

	router.GET("/ws", hub.ServeWS)
	router.GET("/ws/account", social.ServeAccountWS)
	router.POST("/internal/livekit/webhook", hub.MediaWebhook)
	router.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.ListenAndServe()
	}()
	log.Printf("speakwhat server listening on :%s", cfg.Port)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	case sig := <-stop:
		log.Printf("received %s, shutting down", sig)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("http shutdown: %v", err)
	}

	// 先关闭 WebSocket 连接并等待清理完成，再关闭数据库与 Redis。
	hub.Close()
	stopWorkers()
	social.Close()
	if err := rdb.Close(); err != nil {
		log.Printf("close redis: %v", err)
	}
	pool.Close()
	log.Println("shutdown complete")
}
