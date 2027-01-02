package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"

	"codebase-app/internal/infrastructure/config"

	_ "github.com/lib/pq"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

func main() {
	config.Configuration(config.WithPath("./"), config.WithFilename(config.DefaultFilename)).Initialize()
	if err := migrate(context.Background()); err != nil {
		log.Fatalf("Database migration failed: %v", err)
	}
}

func migrate(ctx context.Context) error {
	// Goose polls with pg_try_advisory_lock, so this only limits blocking database lock requests.
	db, err := sql.Open("postgres", config.Envs.PostgresDSN()+" lock_timeout=5s")
	if err != nil {
		return errors.New("invalid PostgreSQL connection settings (check POSTGRES_* values)")
	}
	defer db.Close()

	store, err := database.NewStore(database.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := goose.NewProvider(goose.DialectCustom, db, os.DirFS("db/migrations"),
		goose.WithStore(guardedStore{store}), goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	applied, err := provider.Up(ctx)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		log.Print("Database migrations are up to date")
	}
	for _, migration := range applied {
		log.Printf("Applied database migration %d", migration.Source.Version)
	}
	return nil
}

type guardedStore struct{ database.Store }

// Check both conditions in one snapshot before Goose can initialize its history table.
func (s guardedStore) TableExists(ctx context.Context, db database.DBTxConn) (bool, error) {
	var versioned, populated bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM pg_tables WHERE schemaname = current_schema() AND tablename = $1),
		       EXISTS (SELECT 1 FROM pg_class AS c JOIN pg_namespace AS n ON n.oid = c.relnamespace
		               WHERE n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
		                 AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f'))`, s.Tablename()).Scan(&versioned, &populated)
	if err != nil {
		return false, err
	}
	if !versioned && populated {
		return false, errors.New("database contains existing relations but has no goose_db_version table")
	}
	return versioned, nil
}
