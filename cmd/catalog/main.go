package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"log"
	"project-mangahub/internal/db"
	pb "project-mangahub/proto"
	"net"
	"os"
	"strings"
)

type catalog struct {
	pb.UnimplementedCatalogServer
	conn *sql.DB
}

func seed(conn *sql.DB) error {
	tx, err := conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM manga").Scan(&count); err != nil || count > 0 {
		return err
	}
	raw, err := os.ReadFile("data/seed_manga.json")
	if err != nil {
		return err
	}
	var items []*pb.Manga
	if err = json.Unmarshal(raw, &items); err != nil {
		return err
	}
	for _, m := range items {
		_, err = tx.Exec("INSERT INTO manga VALUES(?,?,?,?,?,?,?)", m.Id, m.Title, m.Author, strings.Join(m.Genres, ","), m.Status, m.TotalChapters, m.Description)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

const fields = "id,title,author,genres,status,total_chapters,description"

func read(row interface{ Scan(...any) error }) (*pb.Manga, error) {
	m := new(pb.Manga)
	var genres string
	err := row.Scan(&m.Id, &m.Title, &m.Author, &genres, &m.Status, &m.TotalChapters, &m.Description)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, status.Error(codes.NotFound, "Unknown manga")
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "Catalog read failed")
	}
	m.Genres = strings.Split(genres, ",")
	return m, nil
}
func (s *catalog) SearchManga(ctx context.Context, r *pb.SearchRequest) (*pb.SearchResult, error) {
	rows, err := s.conn.QueryContext(ctx, "SELECT "+fields+" FROM manga WHERE instr(lower(title),lower(?))>0 ORDER BY title", strings.TrimSpace(r.Q))
	if err != nil {
		return nil, status.Error(codes.Internal, "Search failed")
	}
	defer rows.Close()
	out := new(pb.SearchResult)
	for rows.Next() {
		m, err := read(rows)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, m)
	}
	if rows.Err() != nil {
		return nil, status.Error(codes.Internal, "Incomplete search")
	}
	return out, nil
}
func (s *catalog) GetManga(ctx context.Context, r *pb.MangaID) (*pb.Manga, error) {
	return read(s.conn.QueryRowContext(ctx, "SELECT "+fields+" FROM manga WHERE id=?", r.Id))
}
func (s *catalog) UpdateChapters(ctx context.Context, r *pb.Release) (*pb.Manga, error) {
	m, err := read(s.conn.QueryRowContext(ctx, "UPDATE manga SET total_chapters=? WHERE id=? AND total_chapters<? RETURNING "+fields, r.Chapter, r.Id, r.Chapter))
	if status.Code(err) == codes.NotFound {
		if _, lookup := s.GetManga(ctx, &pb.MangaID{Id: r.Id}); lookup != nil {
			return nil, lookup
		}
		return nil, status.Error(codes.InvalidArgument, "Chapter must increase")
	}
	return m, err
}
func main() {
	conn := db.Open(db.Env("CATALOG_DB", "data/catalog.db"), db.CatalogSchema)
	defer conn.Close()
	if err := seed(conn); err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("tcp", db.Env("CATALOG_ADDR", "127.0.0.1:9092"))
	if err != nil {
		log.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterCatalogServer(server, &catalog{conn: conn})
	log.Println("Catalog listening on", listener.Addr())
	log.Fatal(server.Serve(listener))
}
