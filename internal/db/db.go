package db

import (
	"database/sql"
	"log"
	_ "modernc.org/sqlite"
	"os"
)

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func Open(path, schema string) *sql.DB {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		log.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	if _, err = conn.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;" + schema); err != nil {
		log.Fatal(err)
	}
	return conn
}

const AppSchema = `
CREATE TABLE IF NOT EXISTS users (
 id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL,
 password_hash TEXT NOT NULL, created_at TEXT DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS user_library (
 user_id INTEGER REFERENCES users(id) NOT NULL, manga_id TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'plan-to-read' CHECK(status IN ('plan-to-read','reading','completed')),
 current_chapter INTEGER NOT NULL DEFAULT 0 CHECK(current_chapter>=0),
 updated_at TEXT DEFAULT CURRENT_TIMESTAMP, version INTEGER NOT NULL DEFAULT 1,
 PRIMARY KEY(user_id,manga_id)
);`
const CatalogSchema = `
CREATE TABLE IF NOT EXISTS manga (
 id TEXT PRIMARY KEY,title TEXT NOT NULL,author TEXT NOT NULL,
 genres TEXT NOT NULL,status TEXT NOT NULL,total_chapters INTEGER NOT NULL CHECK(total_chapters>0),
 description TEXT NOT NULL
);`
