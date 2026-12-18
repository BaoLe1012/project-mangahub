package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"project-mangahub/internal/auth"
	"project-mangahub/internal/db"
	"project-mangahub/internal/realtime"
	pb "project-mangahub/proto"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

type api struct {
	conn    *sql.DB
	catalog pb.CatalogClient
	admin   string
	// Member B can attach nonblocking TCP and UDP dispatchers at startup.
	progressSaved func(user int64, session string, item libraryItem)
	released      func(manga *pb.Manga)
}

func fail(c *gin.Context, n int, msg string) { c.JSON(n, gin.H{"error": msg}) }
func rpcError(c *gin.Context, err error) {
	switch status.Code(err) {
	case codes.NotFound:
		fail(c, 404, "Unknown manga")
	case codes.InvalidArgument:
		fail(c, 400, "Invalid chapter")
	case codes.Unavailable, codes.DeadlineExceeded:
		fail(c, 503, "Catalog unavailable")
	default:
		fail(c, 500, "Catalog error")
	}
}
func deadline(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), 2*time.Second)
}
func (a *api) get(c *gin.Context, id string) *pb.Manga {
	ctx, cancel := deadline(c)
	defer cancel()
	manga, err := a.catalog.GetManga(ctx, &pb.MangaID{Id: id})
	if err != nil {
		rpcError(c, err)
		return nil
	}
	return manga
}
func (a *api) search(c *gin.Context) {
	ctx, cancel := deadline(c)
	defer cancel()
	result, err := a.catalog.SearchManga(ctx, &pb.SearchRequest{Q: c.Query("q")})
	if err != nil {
		rpcError(c, err)
		return
	}
	if result.Items == nil {
		result.Items = []*pb.Manga{}
	}
	c.JSON(200, gin.H{"items": result.Items})
}
func (a *api) release(c *gin.Context) {
	if a.admin == "" || c.GetHeader("X-Admin-Key") != a.admin {
		fail(c, 403, "Admin key required")
		return
	}
	var body struct{ Chapter int64 }
	if c.ShouldBindJSON(&body) != nil || body.Chapter < 1 {
		fail(c, 400, "Invalid chapter")
		return
	}
	ctx, cancel := deadline(c)
	defer cancel()
	m, err := a.catalog.UpdateChapters(ctx, &pb.Release{Id: c.Param("id"), Chapter: body.Chapter})
	if err != nil {
		rpcError(c, err)
		return
	}
	if a.released != nil {
		a.released(m)
	}
	c.JSON(200, m)
}

type libraryItem struct {
	MangaID string `json:"manga_id"`
	Chapter int64  `json:"current_chapter"`
	Status  string `json:"status"`
	Version int64  `json:"version"`
	Updated string `json:"updated_at"`
}

const columns = "manga_id,current_chapter,status,version,updated_at"

func (i *libraryItem) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&i.MangaID, &i.Chapter, &i.Status, &i.Version, &i.Updated)
}
func (a *api) list(c *gin.Context) {
	rows, err := a.conn.QueryContext(c.Request.Context(), "SELECT "+columns+" FROM user_library WHERE user_id=? ORDER BY manga_id", c.GetInt64("user_id"))
	if err != nil {
		fail(c, 500, "Library unavailable")
		return
	}
	defer rows.Close()
	items := []libraryItem{}
	for rows.Next() {
		var item libraryItem
		if item.scan(rows) != nil {
			fail(c, 500, "Library read failed")
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		fail(c, 500, "Library read failed")
		return
	}
	c.JSON(200, gin.H{"items": items})
}
func (a *api) add(c *gin.Context) {
	var body struct {
		ID string `json:"manga_id"`
	}
	if c.ShouldBindJSON(&body) != nil || body.ID == "" {
		fail(c, 400, "Missing manga_id")
		return
	}
	if a.get(c, body.ID) == nil {
		return
	}
	var item libraryItem
	err := item.scan(a.conn.QueryRowContext(c.Request.Context(), "INSERT INTO user_library(user_id,manga_id) VALUES(?,?) ON CONFLICT DO NOTHING RETURNING "+columns, c.GetInt64("user_id"), body.ID))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, 409, "Already in library")
		return
	}
	if err != nil {
		fail(c, 500, "Insert failed")
		return
	}
	c.JSON(201, item)
}
func (a *api) update(c *gin.Context) {
	var body struct {
		Chapter *int64  `json:"current_chapter"`
		Status  *string `json:"status"`
	}
	if c.ShouldBindJSON(&body) != nil || (body.Chapter == nil && body.Status == nil) {
		fail(c, 400, "Provide current_chapter or status")
		return
	}
	if body.Status != nil {
		switch *body.Status {
		case "reading", "completed", "plan-to-read":
		default:
			fail(c, 400, "Invalid status")
			return
		}
	}
	id := c.Param("id")
	m := a.get(c, id)
	if m == nil {
		return
	}
	if body.Chapter != nil && (*body.Chapter < 0 || *body.Chapter > m.TotalChapters) {
		fail(c, 400, "Chapter out of range")
		return
	}
	uid := c.GetInt64("user_id")
	var item libraryItem
	err := item.scan(a.conn.QueryRowContext(c.Request.Context(), `UPDATE user_library SET current_chapter=COALESCE(?,current_chapter),
 status=COALESCE(?,status),updated_at=CURRENT_TIMESTAMP,version=version+1
 WHERE user_id=? AND manga_id=? RETURNING `+columns, body.Chapter, body.Status, uid, id))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, 404, "Library item missing")
		return
	}
	if err != nil {
		fail(c, 500, "Update failed")
		return
	}
	if a.progressSaved != nil {
		a.progressSaved(uid, c.GetString("session_id"), item)
	}
	c.JSON(200, item)
}
func main() {
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		log.Fatal("Set JWT_SECRET to at least 32 bytes")
	}
	conn := db.Open(db.Env("APP_DB", "data/app.db"), db.AppSchema)
	defer conn.Close()
	client, err := grpc.NewClient(db.Env("CATALOG_ADDR", "127.0.0.1:9092"), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()
	a := api{conn: conn, catalog: pb.NewCatalogClient(client), admin: os.Getenv("ADMIN_KEY")}
	authService := auth.Service{DB: conn, Secret: []byte(secret)}
	router := gin.Default()

	wsHub := realtime.NewWSHub(authService.Verify)
	go wsHub.Run()
	router.GET("/ws", wsHub.HandleWebSocket)
	udpServer := realtime.NewUDPServer()
	go func() {
		if err := udpServer.Start(":9091"); err != nil {
			log.Fatal(err)
		}
	}()
	a.released = func(m *pb.Manga) {
		udpServer.NotifyNewChapter(m.Id, int(m.TotalChapters))
	}
	tcpHub := realtime.NewTCPHub(authService.Verify)
	go func() {
		if err := tcpHub.Start(":9090"); err != nil {
			log.Fatal(err)
		}
	}()
	a.progressSaved = func(user int64, session string, item libraryItem) {
		tcpHub.BroadcastProgress(int(user), item.MangaID, int(item.Chapter), int(item.Version))
	}
	routes := router.Group("/api")
	routes.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	routes.POST("/auth/register", authService.Register)
	routes.POST("/auth/login", authService.Login)
	routes.GET("/manga", a.search)
	routes.GET("/manga/:id", func(c *gin.Context) {
		if m := a.get(c, c.Param("id")); m != nil {
			c.JSON(200, m)
		}
	})
	routes.POST("/admin/manga/:id/release", a.release)
	library := routes.Group("/library", authService.Require)
	library.GET("", a.list)
	library.POST("", a.add)
	library.PUT("/:id/progress", a.update)
	log.Fatal(router.Run(db.Env("HTTP_ADDR", "127.0.0.1:8080")))
}
