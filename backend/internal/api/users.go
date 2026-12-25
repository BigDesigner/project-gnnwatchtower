package api

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/database"
)

const (
	roleAdmin  = "admin"
	roleViewer = "viewer"
	// The recovery command targets this account, so it always exists.
	recoveryAccount = "admin"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// RequireAdmin rejects accounts that may only view monitoring state.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString("role") != roleAdmin {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Bu işlem için yönetici yetkisi gerekli"})
			return
		}
		c.Next()
	}
}

func revokeSessions(username string) {
	sessionsMu.Lock()
	defer sessionsMu.Unlock()
	for token, s := range activeSessions {
		if s.Username == username {
			delete(activeSessions, token)
		}
	}
}

func ListUsers(c *gin.Context) {
	rows, err := database.DB.Query(`SELECT id,username,role,must_change_password,created_at FROM users ORDER BY id`)
	if err != nil {
		c.JSON(500, gin.H{"error": "Kullanıcılar okunamadı"})
		return
	}
	defer rows.Close()
	users := []gin.H{}
	for rows.Next() {
		var id int
		var name, role string
		var mustChange bool
		var created time.Time
		if rows.Scan(&id, &name, &role, &mustChange, &created) != nil {
			c.JSON(500, gin.H{"error": "Kullanıcılar okunamadı"})
			return
		}
		users = append(users, gin.H{"id": id, "username": name, "role": role, "must_change_password": mustChange, "created_at": created, "protected": name == recoveryAccount})
	}
	c.JSON(200, users)
}

func temporaryPasswordHash(c *gin.Context, password string) (string, bool) {
	if len(password) < 8 || len(password) > 72 {
		c.JSON(400, gin.H{"error": "Geçici parola 8 ile 72 karakter arasında olmalıdır"})
		return "", false
	}
	hash, err := database.HashPassword(password)
	if err != nil {
		c.JSON(500, gin.H{"error": "Parola kaydedilemedi"})
		return "", false
	}
	return hash, true
}

// CreateUser adds an account that must replace its temporary password at first sign-in.
func CreateUser(c *gin.Context) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"error": "Geçersiz kullanıcı verisi"})
		return
	}
	input.Username = strings.ToLower(strings.TrimSpace(input.Username))
	if !usernamePattern.MatchString(input.Username) {
		c.JSON(400, gin.H{"error": "Kullanıcı adı 3-32 karakter olmalı; küçük harf, rakam, nokta, tire ve alt çizgi içerebilir"})
		return
	}
	if input.Role != roleAdmin && input.Role != roleViewer {
		c.JSON(400, gin.H{"error": "Geçersiz rol"})
		return
	}
	hash, ok := temporaryPasswordHash(c, input.Password)
	if !ok {
		return
	}
	err := database.WithWriteLock(func() error {
		_, e := database.DB.Exec(`INSERT INTO users(username,password_hash,role,must_change_password) VALUES(?,?,?,1)`, input.Username, hash, input.Role)
		return e
	})
	if err != nil {
		c.JSON(409, gin.H{"error": "Bu kullanıcı adı zaten kayıtlı"})
		return
	}
	c.Set("audit_detail", input.Username+" ("+input.Role+")")
	c.JSON(201, gin.H{"message": "Kullanıcı eklendi. İlk girişte parolasını değiştirecek."})
}

// otherUser loads the requested account and refuses changes to the caller's own.
func otherUser(c *gin.Context) (int, string, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	var name string
	if err != nil || database.DB.QueryRow(`SELECT username FROM users WHERE id=?`, id).Scan(&name) != nil {
		c.JSON(404, gin.H{"error": "Kullanıcı bulunamadı"})
		return 0, "", false
	}
	c.Set("audit_detail", name)
	if name == c.GetString("username") {
		c.JSON(400, gin.H{"error": "Bu işlemi kendi hesabınıza uygulayamazsınız"})
		return 0, "", false
	}
	return id, name, true
}

func ResetUserPassword(c *gin.Context) {
	id, name, ok := otherUser(c)
	if !ok {
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if c.ShouldBindJSON(&input) != nil {
		c.JSON(400, gin.H{"error": "Geçersiz parola verisi"})
		return
	}
	hash, ok := temporaryPasswordHash(c, input.Password)
	if !ok {
		return
	}
	if err := database.WithWriteLock(func() error {
		_, e := database.DB.Exec(`UPDATE users SET password_hash=?,must_change_password=1 WHERE id=?`, hash, id)
		return e
	}); err != nil {
		c.JSON(500, gin.H{"error": "Parola kaydedilemedi"})
		return
	}
	revokeSessions(name)
	c.JSON(200, gin.H{"message": "Geçici parola kaydedildi; açık oturumları kapatıldı."})
}

func DeleteUser(c *gin.Context) {
	id, name, ok := otherUser(c)
	if !ok {
		return
	}
	if name == recoveryAccount {
		c.JSON(400, gin.H{"error": "'admin' hesabı parola kurtarma için gereklidir ve silinemez"})
		return
	}
	if err := database.WithWriteLock(func() error {
		_, e := database.DB.Exec(`DELETE FROM users WHERE id=?`, id)
		return e
	}); err != nil {
		c.JSON(500, gin.H{"error": "Kullanıcı silinemedi"})
		return
	}
	revokeSessions(name)
	c.JSON(200, gin.H{"message": "Kullanıcı silindi."})
}
