package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"

	"github.com/gin-gonic/gin"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	ordersURL := os.Getenv("ORDERS_SERVICE_URL")
	if ordersURL == "" {
		ordersURL = "http://localhost:8081"
	}

	paymentsURL := os.Getenv("PAYMENTS_SERVICE_URL")
	if paymentsURL == "" {
		paymentsURL = "http://localhost:8082"
	}

	ordersTarget, err := url.Parse(ordersURL)
	if err != nil {
		log.Fatalf("Invalid orders service URL: %v", err)
	}

	paymentsTarget, err := url.Parse(paymentsURL)
	if err != nil {
		log.Fatalf("Invalid payments service URL: %v", err)
	}

	ordersProxy := httputil.NewSingleHostReverseProxy(ordersTarget)
	paymentsProxy := httputil.NewSingleHostReverseProxy(paymentsTarget)

	router := gin.Default()

	// Health check
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// Orders routes
	router.Any("/api/v1/orders/*path", func(c *gin.Context) {
		c.Request.URL.Path = "/api/v1/orders" + c.Param("path")
		ordersProxy.ServeHTTP(c.Writer, c.Request)
	})

	// Payments routes
	router.Any("/api/v1/accounts/*path", func(c *gin.Context) {
		c.Request.URL.Path = "/api/v1/accounts" + c.Param("path")
		paymentsProxy.ServeHTTP(c.Writer, c.Request)
	})

	router.Any("/api/v1/accounts", func(c *gin.Context) {
		paymentsProxy.ServeHTTP(c.Writer, c.Request)
	})

	// Orders without trailing path
	router.Any("/api/v1/orders", func(c *gin.Context) {
		ordersProxy.ServeHTTP(c.Writer, c.Request)
	})

	log.Printf("API Gateway starting on port %s", port)
	log.Printf("Orders service: %s", ordersURL)
	log.Printf("Payments service: %s", paymentsURL)

	if err := router.Run(":" + port); err != nil {
		log.Fatalf("Failed to start gateway: %v", err)
	}
}
