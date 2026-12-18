package auth

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Claims struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}
type Service struct {
	DB     *sql.DB
	Secret []byte
}

func (s Service) Verify(raw string) (*Claims, error) {
	claims := new(Claims)
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return s.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithIssuer("mangahub"))
	if err != nil || !token.Valid || claims.UserID <= 0 || claims.ID == "" {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
func (s Service) Require(c *gin.Context) {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	claims, err := s.Verify(raw)
	if !ok || err != nil {
		c.AbortWithStatusJSON(401, gin.H{"error": "Authentication required"})
		return
	}
	c.Set("user_id", claims.UserID)
	c.Set("session_id", claims.ID)
	c.Next()
}

type credentials struct {
	Username string
	Password string
}

func parse(c *gin.Context) *credentials {
	var input credentials
	err := c.ShouldBindJSON(&input)
	input.Username = strings.TrimSpace(input.Username)
	if err != nil || input.Username == "" || len(input.Username) > 64 || len(input.Password) < 8 || len(input.Password) > 72 {
		c.JSON(400, gin.H{"error": "Username required (max 64 bytes), password must be 8 to 72 bytes"})
		return nil
	}
	return &input
}
func (s Service) Register(c *gin.Context) {
	input := parse(c)
	if input == nil {
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "Hash failed"})
		return
	}
	result, err := s.DB.ExecContext(c.Request.Context(), "INSERT INTO users(username,password_hash) VALUES(?,?) ON CONFLICT(username) DO NOTHING", input.Username, string(hash))
	if err != nil {
		c.JSON(500, gin.H{"error": "Registration failed"})
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		c.JSON(409, gin.H{"error": "Username taken"})
		return
	}
	c.JSON(201, gin.H{"message": "Registration successful"})
}
func (s Service) Login(c *gin.Context) {
	input := parse(c)
	if input == nil {
		return
	}
	var id int64
	var hash string
	err := s.DB.QueryRowContext(c.Request.Context(), "SELECT id,password_hash FROM users WHERE username=?", input.Username).Scan(&id, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.JSON(500, gin.H{"error": "Login failed"})
		return
	}
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil {
		c.JSON(401, gin.H{"error": "Invalid credentials"})
		return
	}
	session := make([]byte, 16)
	rand.Read(session)
	claims := Claims{UserID: id, Username: input.Username, RegisteredClaims: jwt.RegisteredClaims{ID: hex.EncodeToString(session), Issuer: "mangahub", ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour))}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.Secret)
	if err != nil {
		c.JSON(500, gin.H{"error": "Signing failed"})
		return
	}
	c.JSON(200, gin.H{"token": token, "user": gin.H{"id": id, "username": input.Username}})
}
