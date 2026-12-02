package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"
	"snmp-monitor/collector-go/internal/probe"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	allowed, err := probe.ParseAllowed(os.Getenv("PROBE_ALLOWED_CIDRS"))
	if err != nil {
		log.Fatal(err)
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatal("invalid probe database configuration")
	}
	defer db.Close()
	log.Printf("local probe started with %d allowed network ranges", len(allowed))
	probe.Serve(ctx, db, probe.Executor{Allowed: allowed})
}
