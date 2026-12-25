package api

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/database"
)

// Reads are not recorded, except those that hand out secrets.
var auditedRoutes = map[string]string{
	"POST /api/auth/logout":                       "Oturum kapatıldı",
	"POST /api/auth/change-password":              "Parola değiştirildi",
	"GET /api/agent/install/linux":                "Linux ajan kurulum betiği alındı",
	"GET /api/agent/install/windows":              "Windows ajan kurulum betiği alındı",
	"POST /api/agent/:id/upgrade":                 "Ajan güncellemesi istendi",
	"POST /api/agent/upgrade-all":                 "Toplu ajan güncellemesi istendi",
	"POST /api/devices":                           "Cihaz eklendi",
	"PUT /api/devices/:id":                        "Cihaz güncellendi",
	"DELETE /api/devices/:id":                     "Cihaz silindi",
	"POST /api/devices/:id/services":              "Servis izlemesi eklendi",
	"DELETE /api/devices/:id/services/:serviceId": "Servis izlemesi kaldırıldı",
	"PUT /api/incidents/:id/classify":             "Olay sınıflandırıldı",
	"GET /api/backup/export":                      "Yedek indirildi",
	"POST /api/backup/import":                     "Yedek geri yüklendi",
	"PUT /api/settings":                           "Ayarlar değiştirildi",
	"POST /api/settings/test-alert":               "Test bildirimi gönderildi",
	"POST /api/users":                             "Kullanıcı eklendi",
	"POST /api/users/:id/reset-password":          "Kullanıcı parolası sıfırlandı",
	"DELETE /api/users/:id":                       "Kullanıcı silindi",
}

// AuditMiddleware records completed changes with the signed-in account. Request bodies are never stored.
func AuditMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		action, audited := auditedRoutes[c.Request.Method+" "+c.FullPath()]
		target := ""
		if id := c.Param("id"); audited && id != "" {
			target = "#" + id
			var name string
			// Read before the handler runs so a deleted device keeps its name in the record.
			if c.FullPath() != "/api/incidents/:id/classify" && c.FullPath() != "/api/users/:id" && c.FullPath() != "/api/users/:id/reset-password" &&
				database.DB != nil && database.DB.QueryRow(`SELECT name FROM devices WHERE id=?`, id).Scan(&name) == nil {
				target += " " + name
			}
		}
		c.Next()
		if !audited {
			return
		}
		detail := c.GetString("audit_detail")
		if status := c.Writer.Status(); status >= 400 {
			action += " (reddedildi)"
			detail = fmt.Sprintf("HTTP %d %s", status, detail)
		}
		database.LogActivity(c.GetString("username"), action, target, detail)
	}
}

// Unauthenticated callers can cause failed sign-ins, so their records are rate limited.
var failedLoginRecords = newIngestionBudget(0.1, 20, 1)

func recordFailedLogin(ip string) {
	if failedLoginRecords.allow("all") {
		// The submitted name is left out: people sometimes type a password there.
		database.LogActivity("-", "Hatalı giriş denemesi", ip, "")
	}
}

// GetActivity lists the newest operator actions and monitoring alerts.
func GetActivity(c *gin.Context) {
	rows, err := database.DB.Query(`SELECT id,created_at,actor,action,target,detail FROM activity_log ORDER BY id DESC LIMIT 300`)
	if err != nil {
		c.JSON(500, gin.H{"error": "İşlem kaydı okunamadı"})
		return
	}
	defer rows.Close()
	list := []gin.H{}
	for rows.Next() {
		var id int64
		var at time.Time
		var actor, action, target, detail string
		if rows.Scan(&id, &at, &actor, &action, &target, &detail) != nil {
			c.JSON(500, gin.H{"error": "İşlem kaydı okunamadı"})
			return
		}
		list = append(list, gin.H{"id": id, "created_at": at, "actor": actor, "action": action, "target": target, "detail": detail})
	}
	c.JSON(200, list)
}
