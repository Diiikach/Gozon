package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"

	"github.com/dikach/gozon/pkg/config"
	"github.com/dikach/gozon/pkg/database"
	"github.com/dikach/gozon/pkg/rabbitmq"
	"github.com/dikach/gozon/services/orders/handler"
	"github.com/dikach/gozon/services/orders/repository"
	"github.com/dikach/gozon/services/orders/service"
)

func main() {
	cfg := config.LoadConfig()

	// Database
	db, err := database.NewPostgresDB(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer db.Close()

	// RabbitMQ
	rmq, err := rabbitmq.NewRabbitMQ(cfg.RabbitMQURL)
	if err != nil {
		log.Fatalf("Failed to connect to RabbitMQ: %v", err)
	}
	defer rmq.Close()

	// Repository
	repo := repository.NewOrdersRepository(db)

	// Initialize schema
	ctx := context.Background()
	if err := repo.InitSchema(ctx); err != nil {
		log.Fatalf("Failed to initialize schema: %v", err)
	}

	// Service
	svc := service.NewOrdersService(repo, rmq)

	// Start outbox processor (publishes payment requests to queue)
	go svc.StartOutboxProcessor(ctx)

	// Start payment result processor (consumes payment results from queue)
	go func() {
		if err := svc.StartPaymentResultProcessor(ctx); err != nil {
			log.Fatalf("Failed to start payment result processor: %v", err)
		}
	}()

	// Handler
	h := handler.NewOrdersHandler(svc)

	// Router
	router := gin.Default()
	h.RegisterRoutes(router)

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := router.Run(":" + cfg.Port); err != nil {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	log.Printf("Orders service started on port %s", cfg.Port)

	<-quit
	log.Println("Shutting down orders service...")
}
