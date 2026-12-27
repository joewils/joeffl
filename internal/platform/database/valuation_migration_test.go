package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
)

func TestValuationMigrationUpgradesReportsAndRefusesToDropRecords(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MARIADB_TEST_DSN"))
	if dsn == "" {
		t.Skip("set MARIADB_TEST_DSN or run make test")
	}
	root, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	admin := openMariaDBTestAdmin(t, ctx, root)
	name := "joeffl_values_upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE DATABASE `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_bin", name)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(cleanup, fmt.Sprintf("DROP DATABASE IF EXISTS `%s`", name)); err != nil {
			t.Error(err)
		}
	})
	cfg := root.Clone()
	cfg.DBName, cfg.MultiStatements = name, false
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	migrate := func(run func() error) error {
		migrationMu.Lock()
		defer migrationMu.Unlock()
		goose.SetBaseFS(mariaDBMigrationFiles)
		if err := goose.SetDialect("mysql"); err != nil {
			return err
		}
		return run()
	}
	upTo := func(version int64) error {
		return migrate(func() error { return goose.UpToContext(ctx, db, mariaDBMigrationDirectory, version) })
	}
	downTo := func(version int64) error {
		return migrate(func() error { return goose.DownToContext(ctx, db, mariaDBMigrationDirectory, version) })
	}
	execute := func(statement string, args ...any) error {
		_, err := db.ExecContext(ctx, statement, args...)
		return err
	}
	if err := upTo(11); err != nil {
		t.Fatal(err)
	}
	organization, license, book, user := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, seed := range []struct {
		statement string
		args      []any
	}{
		{`INSERT INTO organizations (id, slug, display_name, status) VALUES (?, 'upgrade', 'Upgrade', 'active')`, []any{organization}},
		{`INSERT INTO licenses (organization_id, id, display_name, license_type, created_by_user_id) VALUES (?, ?, 'License', 'personal', ?)`, []any{organization, license, user}},
		{`INSERT INTO bound_books (organization_id, id, license_id, display_name, category, created_by_user_id) VALUES (?, ?, ?, 'Book', 'mixed', ?)`, []any{organization, book, license, user}},
		{`INSERT INTO report_runs (organization_id, id, report_kind, format, format_version, book_id, requested_by_user_id) VALUES (?, ?, 'bound_book', 'csv', 'v1', ?, ?)`, []any{organization, uuid.NewString(), book, user}},
	} {
		if err := execute(seed.statement, seed.args...); err != nil {
			t.Fatalf("%s: %v", seed.statement, err)
		}
	}
	if err := upTo(12); err != nil {
		t.Fatalf("upgrade with existing reports: %v", err)
	}
	if err := downTo(11); err != nil {
		t.Fatalf("roll back an unused migration: %v", err)
	}
	if err := upTo(12); err != nil {
		t.Fatalf("reapply migration: %v", err)
	}
	insertReport := `INSERT INTO report_runs (organization_id, id, report_kind, format, format_version, requested_by_user_id) VALUES (?, ?, ?, 'pdf', 'v1', ?)`
	if err := execute(insertReport, organization, uuid.NewString(), "bound_book", user); err == nil {
		t.Fatal("a bound-book report without a book must be rejected")
	}
	if err := execute(insertReport, organization, uuid.NewString(), "insurance_inventory", user); err != nil {
		t.Fatalf("whole-collection insurance report: %v", err)
	}
	if err := downTo(11); err == nil || !strings.Contains(err.Error(), "refusing to drop") {
		t.Fatalf("rollback with insurance reports error=%v", err)
	}
	if err := verifyMariaDBSchema(ctx, db); err != nil {
		t.Fatalf("refused rollback changed the schema: %v", err)
	}
}
