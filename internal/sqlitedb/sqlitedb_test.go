package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestOpenAppliesSchema 验证已有库打开后与建表语句一致：补上缺少的列，删除未定义的表与索引，Reclaim 后空闲页交还文件系统
func TestOpenAppliesSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE items (id TEXT PRIMARY KEY, name TEXT NOT NULL);
INSERT INTO items VALUES ('a', 'first'), ('b', 'second');
CREATE INDEX items_name_legacy ON items(name);
CREATE INDEX items_size ON items(name);
CREATE TABLE legacy (data BLOB);
INSERT INTO legacy SELECT zeroblob(4096) FROM (WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 256) SELECT i FROM n);`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	schema := `CREATE TABLE IF NOT EXISTS items (id TEXT PRIMARY KEY, name TEXT NOT NULL, size INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS items_size ON items(size);`
	db, err := Open(path, schema, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	objects, err := schemaObjects(db)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(objects))
	for name, object := range objects {
		names = append(names, object.kind+":"+name)
	}
	slices.Sort(names)
	if strings.Join(names, ",") != "index:items_size,table:items" {
		t.Fatalf("表结构对象 = %v", names)
	}
	var indexedColumn string
	if err := db.QueryRow(`SELECT name FROM pragma_index_info('items_size')`).Scan(&indexedColumn); err != nil || indexedColumn != "size" {
		t.Fatalf("index used column %q, err=%v", indexedColumn, err)
	}
	var sizes string
	if err := db.QueryRow(`SELECT group_concat(id || '=' || size, ',') FROM (SELECT id, size FROM items ORDER BY id)`).Scan(&sizes); err != nil || sizes != "a=0,b=0" {
		t.Fatalf("补列后的记录 = %q err=%v", sizes, err)
	}
	if err := Reclaim(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var mode, free int
	if err := db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil || mode != incrementalVacuum {
		t.Fatalf("auto_vacuum = %d err=%v", mode, err)
	}
	if err := db.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil || free != 0 {
		t.Fatalf("freelist_count = %d err=%v", free, err)
	}
}

func TestMigrationAndSchemaCleanupAreAtomic(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "rollback"}[fail], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "migration.db")
			old, err := sql.Open(driverName, path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := old.Exec(`CREATE TABLE states (seq INTEGER PRIMARY KEY, id TEXT UNIQUE, data BLOB);
INSERT INTO states VALUES (7, 'fixture', X'010203');
CREATE TABLE totals (row_count INTEGER);
INSERT INTO totals VALUES (100);`); err != nil {
				t.Fatal(err)
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}
			const schema = `CREATE TABLE IF NOT EXISTS nodes (seq INTEGER PRIMARY KEY, id TEXT UNIQUE, data BLOB);
CREATE TABLE IF NOT EXISTS totals (api_key TEXT PRIMARY KEY, row_count INTEGER NOT NULL) WITHOUT ROWID;`
			sentinel := errors.New("migration failed")
			db, err := OpenWithMigration(path, schema, 0, func(tx *sql.Tx) error {
				if _, err := tx.Exec(`INSERT INTO nodes SELECT seq, id, data FROM states;
INSERT INTO totals SELECT '', COUNT(*) FROM nodes;`); err != nil {
					return err
				}
				if fail {
					return sentinel
				}
				return nil
			}, "totals")
			if fail {
				if !errors.Is(err, sentinel) || db != nil {
					t.Fatalf("failed migration returned %v, %v", db, err)
				}
				db, err = sql.Open(driverName, path)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			objects, err := schemaObjects(db)
			if err != nil {
				t.Fatal(err)
			}
			want, absent := "nodes", "states"
			if fail {
				want, absent = absent, want
			}
			if objects[want].kind != "table" || objects[absent].kind != "" {
				t.Fatalf("migration left partial schema: %v", objects)
			}
			var seq int
			var data string
			if err := db.QueryRow(`SELECT seq, hex(data) FROM `+want+` WHERE id = 'fixture'`).Scan(&seq, &data); err != nil || seq != 7 || data != "010203" {
				t.Fatalf("migration changed ordering or payload: %d, %q, %v", seq, data, err)
			}
			wantTotal := 1
			if fail {
				wantTotal = 100
			}
			var total int
			if err := db.QueryRow(`SELECT row_count FROM totals`).Scan(&total); err != nil || total != wantTotal {
				t.Fatalf("migration left partial aggregate: %d, %v", total, err)
			}
		})
	}
}

// TestOpenRestoresIndexAfterDowngradeAndReupgrade 验证升级后被旧版本把索引改回单列再升级打开时，复合索引列与查询计划能恢复
func TestOpenRestoresIndexAfterDowngradeAndReupgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "downgrade.db")
	newSchema := `CREATE TABLE IF NOT EXISTS requests (id TEXT PRIMARY KEY, time INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS requests_time ON requests(time, id);`
	// 1. 新版本建库（写入复合索引与 user_version）
	db, err := Open(path, newSchema, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO requests VALUES ('a', 100), ('b', 200), ('c', 200)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// 2. 模拟旧版本打开新库：按旧结构把 requests_time 改回单列索引，但不改 PRAGMA user_version
	legacy, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`DROP INDEX IF EXISTS requests_time;
CREATE INDEX requests_time ON requests(time);`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	// 3. 再次以新版本打开，断言复合索引 (time, id) 与无 TEMP B-TREE 查询计划均已恢复
	db, err = Open(path, newSchema, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM pragma_index_info('requests_time') ORDER BY seqno`)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name)
	}
	_ = rows.Close()
	if strings.Join(cols, ",") != "time,id" {
		t.Fatalf("索引列 = %v, want [time id]", cols)
	}
	planRows, err := db.Query(`EXPLAIN QUERY PLAN SELECT id FROM requests WHERE time >= 0 AND (time, id) < (200, 'c') ORDER BY time DESC, id DESC LIMIT 10`)
	if err != nil {
		t.Fatal(err)
	}
	var details []string
	for planRows.Next() {
		var id, parent, notused int
		var detail string
		if err := planRows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatal(err)
		}
		details = append(details, detail)
	}
	_ = planRows.Close()
	plan := strings.Join(details, " | ")
	if !strings.Contains(plan, "requests_time") || strings.Contains(plan, "TEMP B-TREE") {
		t.Fatalf("查询计划未恢复走复合索引: %s", plan)
	}
}

func TestSchemaFingerprintSkipsOnlyWithoutMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fingerprint.db")
	const schema = `CREATE TABLE IF NOT EXISTS items (id INTEGER PRIMARY KEY);
INSERT INTO items DEFAULT VALUES;`
	for index := range 2 {
		db, err := Open(path, schema, 0)
		if err != nil {
			t.Fatal(err)
		}
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count); err != nil || count != 1 {
			t.Fatalf("open %d did not skip unchanged schema: count=%d err=%v", index, count, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for index := range 2 {
		called := false
		db, err := OpenWithMigration(path, schema, 0, func(tx *sql.Tx) error {
			called = true
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("matching fingerprint skipped migration")
		}
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM items`).Scan(&count); err != nil || count != index+2 {
			t.Fatalf("migration open %d: count=%d err=%v", index, count, err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFailedMigrationPreservesFingerprint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")
	const schema = `CREATE TABLE IF NOT EXISTS items (id INTEGER PRIMARY KEY);`
	db, err := Open(path, schema, 0)
	if err != nil {
		t.Fatal(err)
	}
	var before uint32
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("migration failed")
	db, err = OpenWithMigration(path, schema+`CREATE TABLE IF NOT EXISTS added (id INTEGER);`, 0, func(tx *sql.Tx) error {
		return sentinel
	})
	if !errors.Is(err, sentinel) || db != nil {
		t.Fatalf("failed migration returned %v, %v", db, err)
	}
	db, err = sql.Open(driverName, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var after uint32
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&after); err != nil || before != after {
		t.Fatalf("rollback changed fingerprint: %d -> %d, %v", before, after, err)
	}
}
