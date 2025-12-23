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
	"github.com/dikach/gozon/services/payments/handler"
	"github.com/dikach/gozon/services/payments/repository"
	"github.com/dikach/gozon/services/payments/service"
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
	repo := repository.NewPaymentsRepository(db)

	// Initialize schema
	ctx := context.Background()
	if err := repo.InitSchema(ctx); err != nil {
		log.Fatalf("Failed to initialize schema: %v", err)
	}

	// Service
	svc := service.NewPaymentsService(repo, rmq)

	// Start payment processor (consumes payment requests from queue)
	go func() {
		if err := svc.StartPaymentProcessor(ctx); err != nil {
			log.Fatalf("Failed to start payment processor: %v", err)
		}
	}()

	// Start outbox processor (publishes payment results to queue)
	go svc.StartOutboxProcessor(ctx)

	// Handler
	h := handler.NewPaymentsHandler(svc)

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

	log.Printf("Payments service started on port %s", cfg.Port)

	<-quit
	log.Println("Shutting down payments service...")
}
