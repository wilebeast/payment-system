package main

import (
	"context"
	"log"
	"net/http"

	"payment-system/internal/config"
	"payment-system/internal/httpapi"
	"payment-system/internal/messaging"
	"payment-system/internal/repository"
	"payment-system/internal/service"
)

func main() {
	ctx := context.Background()
	cfg := config.Load()

	var store repository.TransactionalStore
	var publisher service.EventPublisher

	if cfg.Store == "postgres" {
		if cfg.DatabaseURL == "" {
			log.Fatal("DATABASE_URL is required when STORE=postgres")
		}
		postgresStore, err := repository.OpenPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Fatal(err)
		}
		defer postgresStore.Close()
		if cfg.AutoMigrate {
			if err := postgresStore.Migrate(ctx); err != nil {
				log.Fatal(err)
			}
		}
		store = postgresStore
		log.Print("using postgres store")
	} else {
		store = repository.NewMemoryStore()
		log.Print("using in-memory store")
	}

	if cfg.KafkaBrokers != "" {
		kafkaPublisher := messaging.NewKafkaPublisher(cfg.KafkaBrokers)
		defer kafkaPublisher.Close()
		publisher = kafkaPublisher
		log.Printf("using kafka outbox publisher: %s", cfg.KafkaBrokers)
	}

	app := service.NewAppWithStore(store, publisher)
	server := httpapi.NewServer(app)

	log.Printf("payment server listening on http://%s", cfg.Addr)
	if err := http.ListenAndServe(cfg.Addr, server); err != nil {
		log.Fatal(err)
	}
}
