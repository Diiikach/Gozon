package database

import (
	"database/sql"
	"log"
	"time"

	_ "github.com/lib/pq"
)

func NewPostgresDB(connStr string) (*sql.DB, error) {
	var db *sql.DB
	var err error

	// Retry connection with exponential backoff
	for i := 0; i < 10; i++ {
		db, err = sql.Open("postgres", connStr)
		if err != nil {
			log.Printf("Failed to open database: %v, retrying in %d seconds...", err, i+1)
			time.Sleep(time.Duration(i+1) * time.Second)
			continue
		}

		err = db.Ping()
		if err != nil {
			log.Printf("Failed to ping database: %v, retrying in %d seconds...", err, i+1)
			time.Sleep(time.Duration(i+1) * time.Second)
			continue
		}

		log.Println("Connected to database")
		return db, nil
	}

	return nil, err
}
