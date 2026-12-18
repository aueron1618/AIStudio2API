// Package sqlitedb 以原生 SQLite 打开服务的本地数据库
package sqlitedb

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mattn/go-sqlite3"
)

const driverName = "sqlite3_aistudio2api"

const connectPragmas = `PRAGMA busy_timeout = 10000;
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA journal_size_limit = 524288;`

// incrementalVacuum 是 PRAGMA auto_vacuum 表示增量收缩的值
const incrementalVacuum = 2

func init() {
	sql.Register(driverName, &sqlite3.SQLiteDriver{ConnectHook: func(conn *sqlite3.SQLiteConn) error {
		_, err := conn.Exec(connectPragmas, nil)
		return err
	}})
}

// Open 打开或创建数据库，每个连接缓存最近用过的 statements 条预编译语句；新库与非增量收缩的已有库先整理为增量收缩，再为已有表补上缺少的列、执行 schema 并删除 schema 没有定义的对象
func Open(path string, schema string, statements int) (*sql.DB, error) {
	return OpenWithMigration(path, schema, statements, nil)
}

// OpenWithMigration runs migrate after creating the new schema and before dropping obsolete objects.
// Tables listed in derived are recreated when their definitions change; migrate can repopulate them in the same transaction.
func OpenWithMigration(path string, schema string, statements int, migrate func(*sql.Tx) error, derived ...string) (*sql.DB, error) {
	db, err := sql.Open(driverName, fmt.Sprintf("file:%s?_stmt_cache_size=%d", filepath.ToSlash(path), statements))
	if err != nil {
		return nil, err
	}
	if err := useIncrementalVacuum(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	if err := applySchema(db, schema, migrate, derived); err != nil {
		return nil, errors.Join(fmt.Errorf("同步表结构: %w", err), db.Close())
	}
	return db, nil
}

func useIncrementalVacuum(db *sql.DB) error {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var mode int
	if err := conn.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return fmt.Errorf("读取收缩模式: %w", err)
	}
	if mode == incrementalVacuum {
		return nil
	}
	if _, err := conn.ExecContext(ctx, `PRAGMA auto_vacuum = INCREMENTAL`); err != nil {
		return fmt.Errorf("设置收缩模式: %w", err)
	}
	if _, err := conn.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("整理数据库: %w", err)
	}
	return nil
}

// schemaFingerprint 返回 schema、derived 与 SQLite schema_version 的 31 位正整数 FNV-1a 指纹，存入 PRAGMA user_version
func schemaFingerprint(schema string, derived []string, schemaVersion uint32) uint32 {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(schema))
	if len(derived) > 0 {
		sorted := slices.Clone(derived)
		slices.Sort(sorted)
		for _, name := range sorted {
			_, _ = hasher.Write([]byte{0})
			_, _ = hasher.Write([]byte(name))
		}
	}
	var versionBytes [4]byte
	binary.LittleEndian.PutUint32(versionBytes[:], schemaVersion)
	_, _ = hasher.Write(versionBytes[:])
	version := hasher.Sum32() & 0x7fffffff
	if version == 0 {
		return 1
	}
	return version
}

// applySchema synchronizes schema and migration atomically. Only opens without a
// migration may skip schema comparison when the stored fingerprint matches.
func applySchema(db *sql.DB, schema string, migrate func(*sql.Tx) error, derived []string) (err error) {
	var schemaVersion, userVersion uint32
	if migrate == nil {
		if err := db.QueryRow(`PRAGMA schema_version`).Scan(&schemaVersion); err == nil && schemaVersion > 0 {
			wantVersion := schemaFingerprint(schema, derived, schemaVersion)
			if err := db.QueryRow(`PRAGMA user_version`).Scan(&userVersion); err == nil && userVersion == wantVersion {
				var objectCount int
				if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type IN ('table', 'index') AND name NOT LIKE 'sqlite_%'`).Scan(&objectCount); err == nil && objectCount > 0 {
					return nil
				}
			}
		}
	}
	defined, err := sql.Open(driverName, ":memory:")
	if err != nil {
		return err
	}
	defer defined.Close()
	defined.SetMaxOpenConns(1)
	if _, err := defined.Exec(schema); err != nil {
		return err
	}
	want, err := schemaObjects(defined)
	if err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	have, err := schemaObjects(tx)
	if err != nil {
		return err
	}
	for name, object := range want {
		current := have[name]
		if current.kind != object.kind {
			continue
		}
		switch {
		case current.definition != object.definition && (object.kind == "index" || object.kind == "table" && slices.Contains(derived, name)):
			if _, err := tx.Exec(`DROP ` + strings.ToUpper(object.kind) + ` IF EXISTS ` + quoteIdentifier(name)); err != nil {
				return err
			}
		case object.kind == "table":
			if err := addMissingColumns(defined, tx, name); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	if migrate != nil {
		if err := migrate(tx); err != nil {
			return err
		}
	}
	for name, object := range have {
		if _, ok := want[name]; !ok {
			if _, err := tx.Exec(`DROP ` + strings.ToUpper(object.kind) + ` IF EXISTS ` + quoteIdentifier(name)); err != nil {
				return err
			}
		}
	}
	var finalSchemaVersion uint32
	if err := tx.QueryRow(`PRAGMA schema_version`).Scan(&finalSchemaVersion); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaFingerprint(schema, derived, finalSchemaVersion))); err != nil {
		return err
	}
	return tx.Commit()
}

type schemaDatabase interface {
	Query(string, ...any) (*sql.Rows, error)
	Exec(string, ...any) (sql.Result, error)
}

type schemaObject struct {
	kind, definition string
}

// schemaObjects reads the names and definitions of non-internal tables, indexes, views, and triggers.
func schemaObjects(db schemaDatabase) (map[string]schemaObject, error) {
	rows, err := db.Query(`SELECT name, type, COALESCE(sql, '') FROM sqlite_master WHERE type IN ('table', 'index', 'view', 'trigger') AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objects := make(map[string]schemaObject)
	for rows.Next() {
		var name string
		var object schemaObject
		if err := rows.Scan(&name, &object.kind, &object.definition); err != nil {
			return nil, err
		}
		objects[name] = object
	}
	return objects, rows.Err()
}

// addMissingColumns 按 defined 中同名表的列定义为 db 中的表追加缺少的列
func addMissingColumns(defined *sql.DB, db schemaDatabase, table string) error {
	existing := make(map[string]bool)
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return errors.Join(err, rows.Close())
		}
		existing[name] = true
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	rows, err = defined.Query(`SELECT name, type, "notnull", dflt_value FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	var additions []string
	for rows.Next() {
		var name, kind string
		var notNull bool
		var fallback sql.NullString
		if err := rows.Scan(&name, &kind, &notNull, &fallback); err != nil {
			return errors.Join(err, rows.Close())
		}
		if existing[name] {
			continue
		}
		column := quoteIdentifier(name) + " " + kind
		if notNull {
			column += " NOT NULL"
		}
		if fallback.Valid {
			column += " DEFAULT " + fallback.String
		}
		additions = append(additions, `ALTER TABLE `+quoteIdentifier(table)+` ADD COLUMN `+column)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, addition := range additions {
		if _, err := db.Exec(addition); err != nil {
			return err
		}
	}
	return nil
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Reclaim 把空闲页交还文件系统并截短 WAL 文件，incremental_vacuum 每交还一页返回一行，读完全部行才交还全部空闲页
func Reclaim(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `PRAGMA incremental_vacuum`)
	if err != nil {
		return fmt.Errorf("交还空闲页: %w", err)
	}
	for rows.Next() {
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("交还空闲页: %w", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return fmt.Errorf("截短 WAL: %w", err)
	}
	return nil
}
