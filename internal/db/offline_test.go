package db

import "testing"

func TestOfflineCatalogUpgrade(t *testing.T) {
	ctx := t.Context()
	d, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := d.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY)`)
	names, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name.Name() >= "010" {
			break
		}
		if err := applyMigration(ctx, d, name.Name()); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO feeds(id,title,url) VALUES(10,'Stories','https://test.invalid');
          INSERT INTO articles(id,feed_id,guid,url,title,published_at)
          VALUES(1,10,'test','https://test.invalid/1','Story','2026-01-01T00:00:00Z');`)
	if err := Migrate(ctx, d); err != nil {
		t.Fatal(err)
	}
	check := func(previous, read, content int64) int64 {
		t.Helper()
		var seq, revision, version, feeds int64
		err := d.QueryRow(ctx, `SELECT seq,read_revision,content_revision,
            (SELECT count(*) FROM offline_items WHERE feed_id=10)
            FROM articles a JOIN offline_items i ON i.article_id=a.id WHERE a.id=1`).
			Scan(&seq, &revision, &version, &feeds)
		if err != nil || seq <= previous || revision != read || version != content || feeds != 1 {
			t.Fatalf("position=%d read=%d text=%d feeds=%d: %v", seq, revision, version, feeds, err)
		}
		return seq
	}
	pos := check(0, 0, 0)
	exec(`UPDATE articles SET is_read=0 WHERE id=1`)
	pos = check(pos, 1, 0)
	exec(`UPDATE articles SET is_saved=1 WHERE id=1`)
	pos = check(pos, 1, 0)
	exec(`UPDATE articles SET extracted_text='Body' WHERE id=1`)
	pos = check(pos, 1, 1)
	exec(`UPDATE articles SET is_read=1 WHERE id=1`)
	check(pos, 2, 1)
	exec(`DELETE FROM feeds WHERE id=10`)
	var remaining int
	if err := d.QueryRow(ctx, `SELECT count(*) FROM offline_items WHERE article_id=1 OR feed_id=10`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("remaining entries=%d: %v", remaining, err)
	}
}
