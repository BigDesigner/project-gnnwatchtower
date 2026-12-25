package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"gnnwatchtower/internal/backup"
	"gnnwatchtower/internal/database"
	"gnnwatchtower/internal/incident"
	"gnnwatchtower/internal/models"
	"gnnwatchtower/internal/monitor"
	"gnnwatchtower/internal/version"
)

func latestAgentVersion() string {
	var latest string
	if database.DB != nil {
		_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'agent_latest_version'").Scan(&latest)
	}
	latest = version.Normalize(latest)
	if latest == "" {
		latest = version.Normalize(version.Get())
	}
	return latest
}

// GetDashboardStats returns high-level system summary
func GetDashboardStats(c *gin.Context) {
	devices, err := loadDevices()
	if err != nil {
		c.JSON(500, gin.H{"error": "Envanter okunamadı"})
		return
	}
	counts := map[string]int{"online": 0, "offline": 0, "unknown": 0, "stale": 0, "maintenance": 0, "paused": 0}
	categories := map[string]int{"server": 0, "website": 0, "icmp": 0}
	for _, d := range devices {
		counts[d.ObservationState]++
		categories[d.MonitoringMode]++
	}
	var ratio *float64
	observed := counts["online"] + counts["offline"]
	if observed > 0 {
		r := float64(counts["online"]) * 100 / float64(observed)
		ratio = &r
	}
	var company, location string
	_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key='client_company_name'").Scan(&company)
	_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key='client_location'").Scan(&location)
	c.JSON(200, gin.H{
		"total_devices":                   len(devices),
		"status_counts":                   counts,
		"category_counts":                 categories,
		"current_reachability_percentage": ratio,
		"reachability_observed_count":     observed,
		"client_company_name":             company,
		"client_location":                 location,
		"server_version":                  version.Normalize(version.Get()),
		"latest_agent_version":            latestAgentVersion(),
	})
}

func GetDevices(c *gin.Context) {
	devices, err := loadDevices()
	if err != nil {
		c.JSON(500, gin.H{"error": "Envanter okunamadı"})
		return
	}
	if c.GetString("role") != roleAdmin {
		for i := range devices {
			devices[i].AgentToken = ""
		}
	}
	c.JSON(200, devices)
}

func getServices(devID int) []models.ServiceMonitored {
	var list []models.ServiceMonitored
	if database.DB == nil {
		return list
	}
	rows, err := database.DB.Query(`
		SELECT id, device_id, name, check_type, target_port, target_path, expected_status_code, status, response_time_ms, last_check_at, created_at
		FROM services_monitored WHERE device_id = $1
	`, devID)
	if err != nil {
		return list
	}
	defer rows.Close()

	for rows.Next() {
		var s models.ServiceMonitored
		var targetPath sql.NullString
		var lastCheck sql.NullTime
		if err := rows.Scan(&s.ID, &s.DeviceID, &s.Name, &s.CheckType, &s.TargetPort, &targetPath,
			&s.ExpectedStatusCode, &s.Status, &s.ResponseTimeMS, &lastCheck, &s.CreatedAt); err == nil {
			if targetPath.Valid {
				s.TargetPath = targetPath.String
			}
			if lastCheck.Valid {
				s.LastCheckAt = &lastCheck.Time
			}
			list = append(list, s)
		}
	}
	return list
}

// CreateDevice manually registers a validated monitoring target
func CreateDevice(c *gin.Context) {
	var d models.Device
	if c.ShouldBindJSON(&d) != nil {
		c.JSON(400, gin.H{"error": "Geçersiz cihaz verisi"})
		return
	}
	if err := models.NormalizeDevice(&d); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	var token any
	if d.MonitoringMode == models.ModeServer {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			c.JSON(500, gin.H{"error": "Kayıt anahtarı oluşturulamadı"})
			return
		}
		token = hex.EncodeToString(b)
	}
	var id int
	err := database.WithWriteLock(func() error {
		return database.DB.QueryRow(`INSERT INTO devices(name,ip_address,mac_address,device_type,os_version,purpose,location,operator_notes,monitoring_mode,monitoring_profile,check_interval_seconds,agent_token,status) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,'unknown') RETURNING id`, d.Name, d.IPAddress, d.MACAddress, d.DeviceType, d.OSVersion, d.Purpose, d.Location, d.OperatorNotes, d.MonitoringMode, d.MonitoringProfile, d.CheckIntervalSeconds, token).Scan(&id)
	})
	if err != nil {
		c.JSON(409, gin.H{"error": "Hedef zaten kayıtlı veya cihaz kaydedilemedi"})
		return
	}
	incident.DispatchAlert(d.Name, d.IPAddress, "YENİ CİHAZ EKLENDİ", "Cihaz envantere kaydedildi; ilk kontrol bekleniyor.")
	result := gin.H{"id": id, "message": "Cihaz eklendi"}
	if token != nil {
		result["agent_token"] = token
	}
	c.JSON(201, result)
}

func UpdateDevice(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 1 {
		c.JSON(400, gin.H{"error": "Geçersiz cihaz kimliği"})
		return
	}
	var d models.Device
	err = database.DB.QueryRow(`SELECT id,name,ip_address,COALESCE(mac_address,''),device_type,monitoring_mode,COALESCE(os_version,''),COALESCE(purpose,''),COALESCE(location,''),COALESCE(operator_notes,''),monitoring_profile,check_interval_seconds FROM devices WHERE id=?`, id).Scan(&d.ID, &d.Name, &d.IPAddress, &d.MACAddress, &d.DeviceType, &d.MonitoringMode, &d.OSVersion, &d.Purpose, &d.Location, &d.OperatorNotes, &d.MonitoringProfile, &d.CheckIntervalSeconds)
	if err != nil {
		c.JSON(404, gin.H{"error": "Cihaz bulunamadı"})
		return
	}
	oldMode, oldAddress, oldProfile := d.MonitoringMode, d.IPAddress, d.MonitoringProfile
	// Decode over existing metadata so omitted fields remain intact.
	if c.ShouldBindJSON(&d) != nil {
		c.JSON(400, gin.H{"error": "Geçersiz cihaz verisi"})
		return
	}
	if d.MonitoringMode != oldMode || d.ID != id {
		c.JSON(400, gin.H{"error": "Mevcut kaydın izleme kategorisi değiştirilemez"})
		return
	}
	if err = models.NormalizeDevice(&d); err != nil {
		c.JSON(400, gin.H{"error": err.Error()})
		return
	}
	statusCode := 200
	errMsg := ""
	err = database.WithWriteLock(func() error {
		tx, txErr := database.DB.Begin()
		if txErr != nil {
			statusCode = 500
			errMsg = "Kayıt açılamadı"
			return txErr
		}
		defer tx.Rollback()
		_, txErr = tx.Exec(`UPDATE devices SET name=?,ip_address=?,mac_address=?,device_type=?,os_version=?,purpose=?,location=?,operator_notes=?,monitoring_profile=?,check_interval_seconds=?,status=CASE WHEN ip_address!=? THEN 'unknown' ELSE status END,last_checked_at=CASE WHEN ip_address!=? THEN NULL ELSE last_checked_at END,last_probe_latency_ms=CASE WHEN ip_address!=? THEN NULL ELSE last_probe_latency_ms END,updated_at=CURRENT_TIMESTAMP WHERE id=?`, d.Name, d.IPAddress, d.MACAddress, d.DeviceType, d.OSVersion, d.Purpose, d.Location, d.OperatorNotes, d.MonitoringProfile, d.CheckIntervalSeconds, d.IPAddress, d.IPAddress, d.IPAddress, id)
		// Resuming a deliberately suspended monitor requires a new observation.
		if txErr == nil && oldAddress != d.IPAddress {
			_, txErr = tx.Exec(`UPDATE devices SET tls_expires_at=NULL,tls_alert_stage=0 WHERE id=?`, id)
		}
		if txErr == nil && (oldAddress != d.IPAddress || ((oldProfile == "maintenance" || oldProfile == "paused") && d.MonitoringProfile != "maintenance" && d.MonitoringProfile != "paused")) {
			_, txErr = tx.Exec(`UPDATE devices SET last_checked_at=NULL,last_probe_latency_ms=NULL,status='unknown',probe_error='',http_result='' WHERE id=?`, id)
		}
		if txErr != nil {
			statusCode = 409
			errMsg = "Hedef zaten kayıtlı veya güncelleme başarısız"
			return txErr
		}
		if txErr = tx.Commit(); txErr != nil {
			statusCode = 500
			errMsg = "Güncelleme kaydedilemedi"
			return txErr
		}
		return nil
	})
	if err != nil {
		c.JSON(statusCode, gin.H{"error": errMsg})
		return
	}
	c.JSON(200, gin.H{"message": "Cihaz güncellendi"})
}

func DeleteDevice(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz cihaz ID"})
		return
	}

	err = database.WithWriteLock(func() error {
		tx, e := database.DB.Begin()
		if e != nil {
			return fmt.Errorf("Silme işlemi başlatılamadı")
		}
		defer tx.Rollback()
		for _, table := range []string{"services_monitored", "downtime_incidents", "system_metrics", "resource_alerts"} {
			if _, e = tx.Exec("DELETE FROM "+table+" WHERE device_id=?", id); e != nil {
				return fmt.Errorf("Bağlı kayıtlar silinemedi")
			}
		}
		if _, e = tx.Exec("DELETE FROM devices WHERE id=?", id); e != nil {
			return e
		}
		return tx.Commit()
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Cihaz silindi."})
}

// AddServiceToDevice attaches a port/service to monitor on a device
func AddServiceToDevice(c *gin.Context) {
	idStr := c.Param("id")
	devID, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz cihaz ID"})
		return
	}

	if !requireServerMode(c, devID) {
		return
	}

	var input struct {
		Name               string `json:"name" binding:"required"`
		CheckType          string `json:"check_type"`
		TargetPort         int    `json:"target_port" binding:"required"`
		TargetPath         string `json:"target_path"`
		ExpectedStatusCode int    `json:"expected_status_code"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if input.CheckType == "" {
		input.CheckType = "tcp_port"
	}
	if input.ExpectedStatusCode == 0 {
		input.ExpectedStatusCode = 200
	}

	if input.TargetPort < 1 || input.TargetPort > 65535 || (input.CheckType != "tcp_port" && input.CheckType != "http") || (input.TargetPath != "" && !strings.HasPrefix(input.TargetPath, "/")) {
		c.JSON(400, gin.H{"error": "Geçersiz servis hedefi"})
		return
	}
	var servID int
	err = database.WithWriteLock(func() error {
		return database.DB.QueryRow(`
			INSERT INTO services_monitored (device_id, name, check_type, target_port, target_path, expected_status_code)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, devID, input.Name, input.CheckType, input.TargetPort, input.TargetPath, input.ExpectedStatusCode).Scan(&servID)
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"id": servID, "message": "Servis izlemeye eklendi."})
}

// DeleteService removes a monitored service
func DeleteService(c *gin.Context) {
	sIDStr := c.Param("serviceId")
	sID, err := strconv.Atoi(sIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz servis ID"})
		return
	}

	err = database.WithWriteLock(func() error {
		_, execErr := database.DB.Exec("DELETE FROM services_monitored WHERE id = $1 AND device_id=$2", sID, c.Param("id"))
		return execErr
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Servis izlemeden kaldırıldı."})
}

func GetIncidents(c *gin.Context) {
	rows, err := database.DB.Query(`
		SELECT i.id, i.device_id, d.name, i.started_at, i.resolved_at, i.duration_seconds,
		       i.classified_cause, i.auto_detection_hypothesis, i.operator_confirmed, 
		       i.operator_notes, i.classified_by, i.created_at
		FROM downtime_incidents i
		JOIN devices d ON d.id = i.device_id
		ORDER BY i.started_at DESC
		LIMIT 200
	`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	var list []models.DowntimeIncident
	for rows.Next() {
		var inc models.DowntimeIncident
		var resAt sql.NullTime
		var dur sql.NullInt32
		var hypo, notes, by sql.NullString

		if err := rows.Scan(&inc.ID, &inc.DeviceID, &inc.DeviceName, &inc.StartedAt, &resAt, &dur,
			&inc.ClassifiedCause, &hypo, &inc.OperatorConfirmed, &notes, &by, &inc.CreatedAt); err == nil {
			if resAt.Valid {
				inc.ResolvedAt = &resAt.Time
			}
			if dur.Valid {
				d := int(dur.Int32)
				inc.DurationSeconds = &d
			}
			if hypo.Valid {
				inc.AutoDetectionHypothesis = hypo.String
			}
			if notes.Valid {
				inc.OperatorNotes = notes.String
			}
			if by.Valid {
				inc.ClassifiedBy = by.String
			}
			list = append(list, inc)
		}
	}

	if list == nil {
		list = []models.DowntimeIncident{}
	}

	c.JSON(http.StatusOK, list)
}

// ClassifyIncident allows operator to tag root cause (Power Cut vs Planned Maintenance vs Crash)
func ClassifyIncident(c *gin.Context) {
	idStr := c.Param("id")
	incID, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz incident ID"})
		return
	}

	var input struct {
		ClassifiedCause string `json:"classified_cause" binding:"required"` // power_outage, planned_maintenance, system_crash, network_failure
		OperatorNotes   string `json:"operator_notes"`
		OperatorName    string `json:"-"`
	}

	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	switch input.ClassifiedCause {
	case "power_outage", "planned_maintenance", "system_crash", "network_failure", "unclassified":
	default:
		c.JSON(400, gin.H{"error": "Geçersiz olay sınıflandırması"})
		return
	}
	// Attribute the decision to the signed-in account, not to a name in the request.
	input.OperatorName = c.GetString("username")

	err = database.WithWriteLock(func() error {
		_, execErr := database.DB.Exec(`
			UPDATE downtime_incidents
			SET classified_cause = $1,
			    operator_notes = $2,
			    operator_confirmed = true,
			    classified_by = $3
			WHERE id = $4
		`, input.ClassifiedCause, input.OperatorNotes, input.OperatorName, incID)
		return execErr
	})

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var devName, devIP string
	_ = database.DB.QueryRow(`
		SELECT d.name, d.ip_address 
		FROM downtime_incidents i 
		JOIN devices d ON d.id = i.device_id 
		WHERE i.id = $1
	`, incID).Scan(&devName, &devIP)

	causeLabel := input.ClassifiedCause
	switch input.ClassifiedCause {
	case "power_outage":
		causeLabel = "Elektrik Kesintisi"
	case "planned_maintenance":
		causeLabel = "Planlı Bakım"
	case "system_crash":
		causeLabel = "Sistem Çökmesi (OS Crash)"
	case "network_failure":
		causeLabel = "Ağ / Switch Bağlantı Arızası"
	}

	detail := fmt.Sprintf("Teşhis: %s. Operatör: %s.", causeLabel, input.OperatorName)
	if input.OperatorNotes != "" {
		detail += fmt.Sprintf(" Not: %s", input.OperatorNotes)
	}
	incident.DispatchAlert(devName, devIP, "KESİNTİ TEŞHİSİ KAYDEDİLDİ", detail)

	c.JSON(http.StatusOK, gin.H{"message": "Kesinti nedeni başarıyla kaydedildi."})
}

// ExportBackup generates a full downloadable JSON backup bundle
func ExportBackup(c *gin.Context) {
	bundle, err := backup.ExportAll()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	filename := fmt.Sprintf("gnnwatchtower-backup-%s.json", time.Now().Format("2006-01-02-150405"))
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Header("Content-Type", "application/json")
	c.JSON(http.StatusOK, bundle)
}

// ImportBackup handles restore of a JSON backup bundle
func ImportBackup(c *gin.Context) {
	file, _, err := c.Request.FormFile("file")
	if err != nil {
		// Fallback to direct raw JSON body
		body, err := io.ReadAll(c.Request.Body)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Yedek dosyası 50 MB sınırını aşıyor"})
			return
		}
		if err != nil || len(body) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Yedek dosyası veya JSON verisi bulunamadı"})
			return
		}
		if err := backup.ImportAll(body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "Yedek başarıyla geri yüklendi."})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Dosya okunamadı"})
		return
	}

	if err := backup.ImportAll(data); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Yedek geri yüklenirken hata oluştu: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Tüm cihazlar, ayarlar ve loglar başarıyla geri yüklendi."})
}

// GetSettings lists system configuration keys as a direct key-value map
func GetSettings(c *gin.Context) {
	rows, err := database.DB.Query("SELECT key, value FROM system_settings WHERE key != 'scan_subnet'")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	settingsMap := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			settingsMap[k] = v
		}
	}
	c.JSON(http.StatusOK, settingsMap)
}

// UpdateSettings updates key-value configurations with bulletproof atomic batch transaction
func UpdateSettings(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database not ready"})
		return
	}

	var input map[string]interface{}
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate all candidate settings before acquiring the database write lock
	sanitized := make(map[string]string, len(input))
	for k, rawVal := range input {
		switch k {
		case "scan_subnet", "agent_update_public_key", "agent_latest_version", "agent_sha256_windows", "agent_sha256_linux":
			continue
		}
		if k == "" || len(k) < 2 {
			continue
		}

		var strVal string
		switch v := rawVal.(type) {
		case string:
			strVal = v
		case float64:
			strVal = fmt.Sprintf("%.0f", v)
		case bool:
			strVal = fmt.Sprintf("%v", v)
		case map[string]interface{}:
			if val, ok := v["value"].(string); ok {
				strVal = val
			} else {
				continue
			}
		default:
			continue
		}

		if k == "agent_enrollment_key" {
			strVal = strings.TrimSpace(strVal)
			if strVal != "" {
				matched, _ := regexp.MatchString(`^[a-zA-Z0-9_\-]{16,64}$`, strVal)
				if !matched {
					c.JSON(http.StatusBadRequest, gin.H{"error": "Ajan kayıt anahtarı yalnızca 16-64 karakter alfanümerik, tire ve alt çizgi içerebilir."})
					return
				}
			}
		} else if k == "default_gateway" {
			strVal = strings.TrimSpace(strVal)
			if strVal != "" && !models.ValidIP(strVal) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "Varsayılan ağ geçidi için geçerli bir tekil IP adresi girin."})
				return
			}
		} else if limit, ok := map[string]int{"cpu_alert_threshold": 100, "ram_alert_threshold": 100, "disk_alert_threshold": 100, "tls_warning_days": 90}[k]; ok {
			strVal = strings.TrimSpace(strVal)
			if n, convErr := strconv.Atoi(strVal); convErr != nil || n < 0 || n > limit {
				c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Uyarı eşikleri 0 ile %d arasında tam sayı olmalıdır; 0 uyarıyı kapatır.", limit)})
				return
			}
		} else if k == "power_outage_threshold_count" {
			strVal = strings.TrimSpace(strVal)
			if strVal != "" {
				n, convErr := strconv.Atoi(strVal)
				if convErr != nil || n < 2 || n > 100 {
					c.JSON(http.StatusBadRequest, gin.H{"error": "Toplu kesinti eşiği 2 ile 100 arasında bir tam sayı olmalıdır."})
					return
				}
			}
		}

		sanitized[k] = strVal
	}

	err := database.WithWriteLock(func() error {
		tx, txErr := database.DB.Begin()
		if txErr != nil {
			return fmt.Errorf("Veritabanı işlemi başlatılamadı: %w", txErr)
		}
		defer tx.Rollback()

		stmt, txErr := tx.Prepare(`
			INSERT INTO system_settings (key, value, updated_at)
			VALUES ($1, $2, CURRENT_TIMESTAMP)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = CURRENT_TIMESTAMP
		`)
		if txErr != nil {
			return fmt.Errorf("SQL hazırlama hatası: %w", txErr)
		}
		defer stmt.Close()

		for k, strVal := range sanitized {
			if _, txErr := stmt.Exec(k, strVal); txErr != nil {
				return fmt.Errorf("Ayar kaydedilemedi: %w", txErr)
			}
		}

		if txErr := tx.Commit(); txErr != nil {
			return fmt.Errorf("İşlem onaylanamadı: %w", txErr)
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	keys := make([]string, 0, len(sanitized))
	for k := range sanitized {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	c.Set("audit_detail", strings.Join(keys, ", ")) // names only; values may be secrets
	c.JSON(http.StatusOK, gin.H{"message": "Ayarlar başarıyla kaydedildi."})
}

type TestAlertRequest struct {
	Channel           string `json:"channel"`
	TelegramBotToken  string `json:"telegram_bot_token"`
	TelegramChatID    string `json:"telegram_chat_id"`
	DiscordWebhookURL string `json:"discord_webhook_url"`
	BrevoAPIKey       string `json:"brevo_api_key"`
	BrevoSenderName   string `json:"brevo_sender_name"`
	BrevoSenderEmail  string `json:"brevo_sender_email"`
	BrevoRecipient    string `json:"brevo_recipient_email"`
}

// TestAlert sends an instant verification message to Telegram, Discord or Brevo
func TestAlert(c *gin.Context) {
	var req TestAlertRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz istek parametreleri"})
		return
	}

	// Fallback to database settings if input fields are empty
	if database.DB != nil {
		if req.TelegramBotToken == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'telegram_bot_token'").Scan(&req.TelegramBotToken)
		}
		if req.TelegramChatID == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'telegram_chat_id'").Scan(&req.TelegramChatID)
		}
		if req.DiscordWebhookURL == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'discord_webhook_url'").Scan(&req.DiscordWebhookURL)
		}
		if req.BrevoAPIKey == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'brevo_api_key'").Scan(&req.BrevoAPIKey)
		}
		if req.BrevoSenderName == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'brevo_sender_name'").Scan(&req.BrevoSenderName)
		}
		if req.BrevoSenderEmail == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'brevo_sender_email'").Scan(&req.BrevoSenderEmail)
		}
		if req.BrevoRecipient == "" {
			_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'brevo_recipient_email'").Scan(&req.BrevoRecipient)
		}
	}

	var companyName, location string
	_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'client_company_name'").Scan(&companyName)
	companyName = strings.TrimSpace(companyName)
	if companyName == "" {
		companyName = "Müşteri Altyapısı"
	}
	_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'client_location'").Scan(&location)
	location = strings.TrimSpace(location)
	if location == "" {
		location = "Merkez Sistem Odası"
	}

	testTimestamp := time.Now().Format("2006-01-02 15:04:05")

	switch strings.ToLower(req.Channel) {
	case "telegram":
		tgMsg := incident.FormatTelegramAlert(
			companyName,
			location,
			"Test Cihazı",
			"127.0.0.1",
			"TEST BAĞLANTISI",
			"GNNwatchtower Telegram entegrasyonu ve bildirim tablosu başarıyla doğrulandı.",
			testTimestamp,
		)
		if err := incident.SendTelegram(req.TelegramBotToken, req.TelegramChatID, tgMsg); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Telegram test bildirimi başarıyla iletildi!"})

	case "discord":
		webhookURL := req.DiscordWebhookURL
		var webhookMsg string
		if strings.Contains(webhookURL, "hooks.slack.com") {
			webhookMsg = incident.FormatSlackAlert(
				companyName,
				location,
				"Test Cihazı",
				"127.0.0.1",
				"TEST BAĞLANTISI",
				"GNNwatchtower Slack entegrasyonu ve bildirim tablosu başarıyla doğrulandı.",
				testTimestamp,
			)
		} else {
			webhookMsg = incident.FormatDiscordAlert(
				companyName,
				location,
				"Test Cihazı",
				"127.0.0.1",
				"TEST BAĞLANTISI",
				"GNNwatchtower Discord entegrasyonu ve bildirim tablosu başarıyla doğrulandı.",
				testTimestamp,
			)
		}
		if err := incident.SendDiscord(webhookURL, webhookMsg); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Discord / Slack test bildirimi başarıyla iletildi!"})

	case "brevo":
		if err := incident.SendBrevoEmail(
			req.BrevoAPIKey,
			req.BrevoSenderName,
			req.BrevoSenderEmail,
			req.BrevoRecipient,
			"Test Cihazı",
			"127.0.0.1",
			"TEST BAĞLANTISI",
			"GNNwatchtower e-posta entegrasyonu başarıyla doğrulandı.",
			testTimestamp,
			companyName,
			location,
		); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Brevo test e-postası başarıyla iletildi!"})

	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Bilinmeyen bildirim kanalı"})
	}
}

// AgentEnroll handles zero-touch agent enrollment
func AgentEnroll(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Veritabanı hazır değil"})
		return
	}

	var req models.AgentEnrollRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz kayıt verisi: " + err.Error()})
		return
	}

	clientIP := c.ClientIP()
	targetIP := strings.TrimSpace(req.LocalIP)
	if targetIP == "" || targetIP == "127.0.0.1" || strings.HasPrefix(targetIP, "127.") || targetIP == "::1" {
		targetIP = clientIP
	}

	// Fix R06: Ensure targetIP is a valid IP address literal (strictly reject URLs, loopback or unparseable formats)
	parsedIP := net.ParseIP(targetIP)
	if parsedIP == nil || !models.ValidIP(targetIP) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz IP adresi biçimi. Yalnızca geçerli IPv4 veya IPv6 adresleri kabul edilir."})
		return
	}
	targetIP = parsedIP.String()

	// Validate Agent Enrollment Key (Fail-closed for unknown devices, self-healing for registered fleet)
	var serverEnrollKey string
	_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'agent_enrollment_key'").Scan(&serverEnrollKey)
	serverEnrollKey = strings.TrimSpace(serverEnrollKey)

	reqEnrollKey := strings.TrimSpace(c.GetHeader("X-Enrollment-Key"))
	if reqEnrollKey == "" {
		reqEnrollKey = strings.TrimSpace(req.EnrollmentKey)
	}

	keyMatches := serverEnrollKey != "" && reqEnrollKey != "" && subtle.ConstantTimeCompare([]byte(reqEnrollKey), []byte(serverEnrollKey)) == 1

	// Lookup existing device once (by machine_uuid, IP, or hostname)
	var devID int
	var existingName string
	if req.MachineUUID != "" {
		_ = database.DB.QueryRow("SELECT id, name FROM devices WHERE machine_uuid = $1", req.MachineUUID).Scan(&devID, &existingName)
	}
	if devID == 0 {
		_ = database.DB.QueryRow("SELECT id, name FROM devices WHERE ip_address = $1", targetIP).Scan(&devID, &existingName)
	}
	if devID == 0 && req.Hostname != "" {
		_ = database.DB.QueryRow("SELECT id, name FROM devices WHERE LOWER(name) = LOWER($1)", req.Hostname).Scan(&devID, &existingName)
	}

	if devID > 0 && !requireServerMode(c, devID) {
		return
	}
	if !keyMatches && devID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Geçersiz veya eksik ajan kayıt anahtarı (Enrollment Key)"})
		return
	}

	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		c.JSON(500, gin.H{"error": "Anahtar üretilemedi"})
		return
	}
	agentToken := hex.EncodeToString(tokenBytes)

	name := strings.TrimSpace(req.Hostname)
	if name == "" {
		name = "Agent-" + targetIP
	}
	if len(name) > 64 {
		name = name[:64]
	}

	devType := "linux"
	if strings.Contains(strings.ToLower(req.OSName), "windows") {
		devType = "windows"
	}

	agentVer := req.AgentVersion
	if agentVer == "" {
		agentVer = version.Get()
	}

	if devID > 0 {
		// Fix R01: Prevent rogue device hijacking and token overwrites.
		var currentToken string
		var registeredIP string
		var registeredAgent bool
		if err := database.DB.QueryRow("SELECT COALESCE(agent_token,''), ip_address, is_agent_installed FROM devices WHERE id = $1", devID).Scan(&currentToken, &registeredIP, &registeredAgent); err != nil {
			c.JSON(500, gin.H{"error": "Ajan kaydı okunamadı"})
			return
		}
		currentToken = strings.TrimSpace(currentToken)

		reqAgentToken := strings.TrimSpace(c.GetHeader("X-Agent-Token"))
		if reqAgentToken == "" {
			reqAgentToken = strings.TrimSpace(req.AgentToken)
		}

		tokenMatches := reqAgentToken != "" && currentToken != "" && subtle.ConstantTimeCompare([]byte(reqAgentToken), []byte(currentToken)) == 1
		isAuthorizedReEnroll := tokenMatches || (!registeredAgent && keyMatches)

		if !isAuthorizedReEnroll {
			if !keyMatches {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "Geçersiz veya eksik ajan kayıt anahtarı (Enrollment Key)"})
				return
			}
			c.JSON(http.StatusConflict, gin.H{
				"error": "Bu cihaz zaten kayıtlıdır. Mevcut cihazın ajan anahtarını yenilemek için geçerli X-Agent-Token sunulmalıdır.",
			})
			return
		}

		// Existing device enrolled!
		updateErr := database.WithWriteLock(func() error {
			_, execErr := database.DB.Exec(`
				UPDATE devices 
				SET agent_token = $1,
				    is_agent_installed = 1,
				    agent_version = $2,
				    machine_uuid = COALESCE(NULLIF($3, ''), machine_uuid),
				    mac_address = COALESCE(NULLIF($4, ''), mac_address),
				    os_version = $5,
				    device_type = $6,
				    status = 'online',
				    agent_upgrade_error = '',
				    agent_shutdown_at = NULL,
				    last_seen_at = CURRENT_TIMESTAMP,
				    updated_at = CURRENT_TIMESTAMP
				WHERE id = $7
			`, agentToken, agentVer, req.MachineUUID, req.MACAddress, req.OSName+" "+req.OSVersion, devType, devID)
			return execErr
		})
		if updateErr != nil {
			c.JSON(500, gin.H{"error": "Ajan kaydı güncellenemedi"})
			return
		}

		log.Printf("[GNNwatchtower Core] Kayıtlı cihaz '%s' (%s) imza anahtarı ve oturum tokenını güncelledi.", existingName, targetIP)
	} else {
		// New device created via Auto-Enrollment!
		insErr := database.WithWriteLock(func() error {
			res, execErr := database.DB.Exec(`
				INSERT INTO devices (name, ip_address, mac_address, device_type, os_version, is_agent_installed, agent_token, agent_version, machine_uuid, status, last_seen_at)
				VALUES ($1, $2, $3, $4, $5, 1, $6, $7, $8, 'online', CURRENT_TIMESTAMP)
			`, name, targetIP, req.MACAddress, devType, req.OSName+" "+req.OSVersion, agentToken, agentVer, req.MachineUUID)
			if execErr != nil {
				return execErr
			}
			id64, _ := res.LastInsertId()
			devID = int(id64)
			return nil
		})
		if insErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Ajan kaydedilemedi: " + insErr.Error()})
			return
		}

		incident.DispatchAlert(name, targetIP, "YENİ AJAN OTOMATİK KAYIT (AUTO-ENROLL)", fmt.Sprintf("Yeni %s sunucusu (%s - v%s) sıfır-dokunuş (zero-touch) ile sisteme kaydedildi.", req.OSName, targetIP, agentVer))
	}

	c.JSON(http.StatusOK, models.AgentEnrollResponse{
		Status:               "enrolled",
		Token:                agentToken,
		DeviceID:             devID,
		CheckIntervalSeconds: 15,
		ServerVersion:        version.Get(),
		UpdatePublicKey:      GetUpdatePublicKeyHex(),
	})
}

// AgentHeartbeat receives periodic telemetry and graceful shutdown events from Windows/Ubuntu agents
func AgentHeartbeat(c *gin.Context) {
	var report models.AgentReport
	if err := c.ShouldBindJSON(&report); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	token := c.GetHeader("X-Agent-Token")
	if token == "" {
		token = report.Token
	}

	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Ajan yetkilendirme tokenı zorunludur"})
		return
	}

	var devID int
	var devName string
	var devIP string
	var devType string
	var upgStatus string
	var upgTarget string

	err := database.DB.QueryRow(`
		SELECT id, name, ip_address, device_type, COALESCE(agent_upgrade_status, 'none'), COALESCE(agent_upgrade_target, '')
		FROM devices 
		WHERE agent_token = $1
	`, token).Scan(&devID, &devName, &devIP, &devType, &upgStatus, &upgTarget)

	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Geçersiz veya yetkilendirilmemiş ajan tokenı"})
		return
	}

	if !allowDeviceReport(c, devID) {
		return
	}
	alertIP := strings.TrimSpace(report.LocalIP)
	if alertIP == "" {
		alertIP = devIP
	}

	if !requireServerMode(c, devID) {
		return
	}

	var profile string
	if database.DB.QueryRow("SELECT monitoring_profile FROM devices WHERE id=?", devID).Scan(&profile) != nil {
		c.JSON(404, gin.H{"error": "Cihaz bulunamadı"})
		return
	}
	if profile == "paused" || profile == "maintenance" {
		c.JSON(200, models.AgentUpgradeInstruction{Status: "monitoring_suspended", Action: "none"})
		return
	}
	// If agent is reporting graceful shutdown
	if report.IsShuttingDown {
		reason := report.ShutdownReason
		if reason == "" {
			reason = "Kullanıcı veya Güncelleme Tarafından Başlatılan Kapatma"
		}

		_ = database.WithWriteLock(func() error {
			_, _ = database.DB.Exec(`
				UPDATE devices 
				SET status = 'offline', last_status_change_at = CURRENT_TIMESTAMP, agent_shutdown_at = CURRENT_TIMESTAMP
				WHERE id = $1
			`, devID)

			// Record planned maintenance incident directly!
			_, _ = database.DB.Exec(`
				INSERT INTO downtime_incidents (device_id, started_at, classified_cause, auto_detection_hypothesis, operator_notes)
				SELECT $1, CURRENT_TIMESTAMP, 'planned_maintenance', 'Ajan Kapanma Bildirimi: ' || $2, 'Ajan tarafından temiz kapanma doğrulandı'
				WHERE NOT EXISTS (SELECT 1 FROM downtime_incidents WHERE device_id = $1 AND resolved_at IS NULL)
			`, devID, reason)
			return nil
		})

		incident.DispatchAlert(devName, alertIP, "PLANLI KAPATMA / YENİDEN BAŞLATMA", "Ajan işletim sistemi temiz kapanma bildirimi iletti: "+reason)

		c.JSON(http.StatusOK, models.AgentUpgradeInstruction{Status: "ack_shutdown", Action: "none"})
		return
	}

	reportVer := version.Normalize(report.AgentVersion)
	latestVer := latestAgentVersion()

	// Handle agent upgrade feedback or automatic detection upon restart
	if report.UpgradeStatus == "success" || ((upgStatus == "pending" || upgStatus == "applying" || upgStatus == "downloading" || upgStatus == "verifying") && upgTarget != "" && version.IsUpToDate(reportVer, upgTarget)) {
		if upgStatus != "success" && upgStatus != "none" {
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec(`
					UPDATE devices 
					SET agent_upgrade_status = 'success',
					    agent_upgrade_target = '',
					    agent_upgrade_error = '',
					    agent_last_upgrade_at = CURRENT_TIMESTAMP,
					    agent_version = COALESCE(NULLIF($1, ''), agent_version)
					WHERE id = $2
				`, reportVer, devID)
				return nil
			})
			upgStatus = "success"
			incident.DispatchAlert(devName, alertIP, "AJAN BAŞARIYLA GÜNCELLENDİ", fmt.Sprintf("Ajan başarıyla v%s sürümüne yükseltildi.", reportVer))
		} else {
			// Already notified; prevent notification spam loop and clear target
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec(`
					UPDATE devices 
					SET agent_upgrade_status = 'none',
					    agent_upgrade_target = '',
					    agent_upgrade_error = '',
					    agent_version = COALESCE(NULLIF($1, ''), agent_version)
					WHERE id = $2
				`, reportVer, devID)
				return nil
			})
			upgStatus = "none"
		}
	} else if upgStatus == "failed" && version.IsUpToDate(reportVer, latestVer) {
		// Clear stale failure state once agent reports an up-to-date version (e.g. after manual upgrade)
		_ = database.WithWriteLock(func() error {
			_, _ = database.DB.Exec(`
				UPDATE devices 
				SET agent_upgrade_status = 'none',
				    agent_upgrade_target = '',
				    agent_upgrade_error = ''
				WHERE id = $1
			`, devID)
			return nil
		})
		upgStatus = "none"
	} else if report.UpgradeStatus != "" && report.UpgradeStatus != "none" {
		// Accept active transition states ('downloading', 'applying') even from 'pending' so subsequent 'failed' stops retry loops.
		// Ignore stale 'failed' when DB was freshly queued as 'pending' so a retry can be dispatched once.
		shouldRecord := report.UpgradeStatus != upgStatus && (upgStatus != "pending" || report.UpgradeStatus == "downloading" || report.UpgradeStatus == "applying")
		if shouldRecord {
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec(`
					UPDATE devices 
					SET agent_upgrade_status = $1,
					    agent_upgrade_error = $2
					WHERE id = $3
				`, report.UpgradeStatus, report.UpgradeError, devID)
				return nil
			})
			upgStatus = report.UpgradeStatus
		}
	}

	// Autonomous Zero-Touch Signer Key Healing:
	// If the agent reported a missing Signer Key error and upgrade is NOT yet pending,
	// challenge the agent ONCE with HTTP 401 Unauthorized so it invokes autoEnroll() to fetch signer.pub.
	// But if upgStatus == "pending", DO NOT challenge; proceed to dispatch the upgrade instruction!
	if (strings.Contains(report.UpgradeError, "Signer Key") || strings.Contains(report.UpgradeError, "anahtari")) && upgStatus != "pending" {
		var healedCount int
		_ = database.DB.QueryRow("SELECT COUNT(*) FROM devices WHERE id = $1 AND agent_upgrade_error = 'key_healed'", devID).Scan(&healedCount)
		if healedCount == 0 {
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec("UPDATE devices SET agent_upgrade_error = 'key_healed' WHERE id = $1", devID)
				return nil
			})
			log.Printf("[GNNwatchtower Core] Ajan '%s' (%s) imza anahtarini otomatik tescil etmek uzere 401 ile yeniden kayda yonlendirildi", devName, alertIP)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Imza anahtari tescili icin otomatik yeniden kayit tetiklendi"})
			return
		}
	}

	// Persist only plausible measurements. Older agents send zero for memory, disk or
	// temperature they could not read, and those are never genuinely zero.
	cpu, ram, disk := measuredPercent(report.CPUUsagePct, true), measuredPercent(report.RAMUsagePct, false), measuredPercent(report.DiskUsagePct, false)
	temp := report.TempCelsius
	if temp != nil && *temp <= 0 {
		temp = nil
	}
	disks := validDisks(report.Disks)
	disksJSON := ""
	if len(disks) > 0 {
		if encoded, e := json.Marshal(disks); e == nil {
			disksJSON = string(encoded)
		}
	}
	var wasSilent bool
	_ = database.DB.QueryRow("SELECT agent_silent FROM devices WHERE id=?", devID).Scan(&wasSilent)

	// Persist heartbeat metrics and resolve open incidents within single-writer serialization
	var resolvedIncidents int64
	_ = database.WithWriteLock(func() error {
		// Auto-resolve any open downtime or planned_maintenance incidents for this device
		if res, execErr := database.DB.Exec(`
			UPDATE downtime_incidents 
			SET resolved_at = CURRENT_TIMESTAMP, 
			    duration_seconds = MAX(0, CAST((strftime('%s', 'now') - strftime('%s', started_at)) AS INTEGER))
			WHERE device_id = $1 AND resolved_at IS NULL
		`, devID); execErr == nil {
			resolvedIncidents, _ = res.RowsAffected()
		}

		// Normal heartbeat update
		agentVer := reportVer
		if agentVer == "" {
			agentVer = "unknown"
		}
		_, _ = database.DB.Exec(`
			UPDATE devices 
			SET status = 'online',
			    is_agent_installed = 1,
			    agent_version = $1,
			    os_version = COALESCE(NULLIF($2, ''), os_version),
			    agent_shutdown_at = NULL,
			    agent_silent = 0,
			    disks_json = $3,
			    last_seen_at = CURRENT_TIMESTAMP,
			    updated_at = CURRENT_TIMESTAMP
			WHERE id = $4
		`, agentVer, report.OSName+" "+report.OSVersion, disksJSON, devID)

		// Save telemetry metrics
		_, _ = database.DB.Exec(`
			INSERT INTO system_metrics (device_id, cpu_usage_pct, ram_usage_pct, disk_usage_pct, temperature_celsius, net_rx_kbps, net_tx_kbps, recorded_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, CURRENT_TIMESTAMP)
		`, devID, cpu, ram, disk, temp, report.NetRxKBps, report.NetTxKBps)

		return nil
	})
	if resolvedIncidents > 0 {
		incident.DispatchAlert(devName, alertIP, "RECOVERY", "Ajan bağlantısı yeniden kuruldu; sunucu tekrar çevrimiçi.")
	}

	if wasSilent {
		database.LogActivity("sistem", "AJAN YENİDEN AKTİF", devName+" ("+alertIP+")", "Ajan yeniden rapor gönderiyor.")
		incident.DispatchAlert(devName, alertIP, "AJAN YENİDEN AKTİF", "Ajan yeniden rapor gönderiyor.")
	}
	incident.EvaluateResources(devID, devName, alertIP, resourceSamples(cpu, ram, disk, disks))

	// Check if this device has a pending upgrade instruction!
	if upgStatus == "pending" {
		platform := "linux"
		if devType == "windows" || strings.Contains(strings.ToLower(report.OSName), "windows") {
			platform = "windows"
		}

		targetVer := version.Normalize(upgTarget)
		if targetVer == "" {
			targetVer = latestVer
		}
		if version.IsUpToDate(reportVer, targetVer) {
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec("UPDATE devices SET agent_upgrade_status = 'none', agent_upgrade_target = '', agent_upgrade_error = '' WHERE id = $1", devID)
				return nil
			})
			c.JSON(http.StatusOK, models.AgentUpgradeInstruction{Status: "ok", Action: "none"})
			return
		}

		checksum := getBinaryChecksum(platform)
		if len(checksum) != 64 {
			log.Printf("[GNNwatchtower Core] Ajan guncellemesi iptal edildi: %s ikili dosyasi bulunamadi", platform)
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec("UPDATE devices SET agent_upgrade_status = 'failed', agent_upgrade_error = $1 WHERE id = $2", "Sunucuda "+platform+" ajan ikilisi bulunamadı", devID)
				return nil
			})
			c.JSON(http.StatusOK, models.AgentUpgradeInstruction{Status: "ok", Action: "none"})
			return
		}
		sig, sigErr := SignAgentUpdate(targetVer, checksum)
		if sigErr != nil || sig == "" {
			log.Printf("[GNNwatchtower Core] Ajan guncellemesi imzalanamadi: %v", sigErr)
			c.JSON(http.StatusOK, models.AgentUpgradeInstruction{Status: "ok", Action: "none"})
			return
		}

		c.JSON(http.StatusOK, models.AgentUpgradeInstruction{
			Status:          "ok",
			Action:          "upgrade",
			TargetVersion:   targetVer,
			DownloadURL:     fmt.Sprintf("/api/agent/download/%s", platform),
			SHA256:          checksum,
			Signature:       sig,
			UpdatePublicKey: GetUpdatePublicKeyHex(),
		})
		return
	}

	c.JSON(http.StatusOK, models.AgentUpgradeInstruction{
		Status: "ok",
		Action: "none",
	})
}

// GetAgentSignerKey returns the appliance Ed25519 update signing public key
func GetAgentSignerKey(c *gin.Context) {
	if signedTLSBootstrap(c) {
		return
	}
	pubKey := GetUpdatePublicKeyHex()
	if pubKey == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Ajan imza anahtarı henüz başlatılmadı"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"public_key": pubKey,
		"algorithm":  "Ed25519",
	})
}

// TriggerAgentUpgrade queues an upgrade instruction for a single device
func TriggerAgentUpgrade(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Veritabanı hazır değil"})
		return
	}

	id := c.Param("id")
	numericID, e := strconv.Atoi(id)
	if e != nil {
		c.JSON(400, gin.H{"error": "Geçersiz cihaz kimliği"})
		return
	}
	if !requireServerMode(c, numericID) {
		return
	}
	targetVersion := latestAgentVersion()

	var isInstalled int
	var currentVersion, currentStatus string
	if err := database.DB.QueryRow(`
		SELECT is_agent_installed, COALESCE(agent_version, ''), COALESCE(agent_upgrade_status, 'none')
		FROM devices
		WHERE id = $1 AND monitoring_mode = 'server'
	`, numericID).Scan(&isInstalled, &currentVersion, &currentStatus); err != nil || isInstalled == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cihaz bulunamadı veya üzerinde ajan kurulu değil"})
		return
	}

	if version.IsUpToDate(currentVersion, targetVersion) {
		if currentStatus != "none" {
			_ = database.WithWriteLock(func() error {
				_, _ = database.DB.Exec(`
					UPDATE devices
					SET agent_upgrade_status = 'none',
					    agent_upgrade_target = '',
					    agent_upgrade_error = ''
					WHERE id = $1
				`, numericID)
				return nil
			})
		}
		c.JSON(http.StatusOK, gin.H{
			"message":            fmt.Sprintf("Ajan zaten güncel sürümde (v%s).", version.Normalize(currentVersion)),
			"already_up_to_date": true,
			"target_version":     targetVersion,
		})
		return
	}

	var rows int64
	err := database.WithWriteLock(func() error {
		res, execErr := database.DB.Exec(`
			UPDATE devices 
			SET agent_upgrade_status = 'pending',
			    agent_upgrade_target = $1,
			    agent_upgrade_error = ''
			WHERE id = $2 AND is_agent_installed = 1 AND monitoring_mode='server'
		`, targetVersion, numericID)
		if execErr != nil {
			return execErr
		}
		rows, _ = res.RowsAffected()
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if rows == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Cihaz bulunamadı veya üzerinde ajan kurulu değil"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":        "Ajan güncelleme talimatı kuyruğa alındı. Bir sonraki heartbeat döngüsünde uygulanacaktır.",
		"target_version": targetVersion,
	})
}

// TriggerAllAgentsUpgrade queues upgrade instructions only for outdated installed server agents
func TriggerAllAgentsUpgrade(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Veritabanı hazır değil"})
		return
	}

	targetVersion := latestAgentVersion()

	rows, err := database.DB.Query(`
		SELECT id, COALESCE(agent_version, '')
		FROM devices
		WHERE is_agent_installed = 1 AND monitoring_mode = 'server'
	`)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var outdatedIDs []int
	for rows.Next() {
		var devID int
		var agentVer string
		if scanErr := rows.Scan(&devID, &agentVer); scanErr == nil {
			if !version.IsUpToDate(agentVer, targetVersion) {
				outdatedIDs = append(outdatedIDs, devID)
			}
		}
	}
	_ = rows.Close()

	if len(outdatedIDs) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"message":        fmt.Sprintf("Tüm kayıtlı ajanlar zaten güncel sürümde (v%s).", targetVersion),
			"queued_count":   0,
			"target_version": targetVersion,
		})
		return
	}

	var count int64
	err = database.WithWriteLock(func() error {
		for _, devID := range outdatedIDs {
			res, execErr := database.DB.Exec(`
				UPDATE devices 
				SET agent_upgrade_status = 'pending',
				    agent_upgrade_target = $1,
				    agent_upgrade_error = ''
				WHERE id = $2 AND is_agent_installed = 1 AND monitoring_mode = 'server'
			`, targetVersion, devID)
			if execErr != nil {
				return execErr
			}
			if n, _ := res.RowsAffected(); n > 0 {
				count += n
			}
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":        fmt.Sprintf("%d adet eski sürümdeki ajana uzaktan güncelleme talimatı iletildi.", count),
		"queued_count":   count,
		"target_version": targetVersion,
	})
}

// GetAgentVersions returns information about available agent binaries and checksums
func GetAgentVersions(c *gin.Context) {
	latestVersion := latestAgentVersion()

	winHash := getBinaryChecksum("windows")
	linuxHash := getBinaryChecksum("linux")
	winSig, _ := SignAgentUpdate(latestVersion, winHash)
	linuxSig, _ := SignAgentUpdate(latestVersion, linuxHash)

	c.JSON(http.StatusOK, gin.H{
		"latest_version":    latestVersion,
		"sha256_windows":    winHash,
		"sha256_linux":      linuxHash,
		"signature_windows": winSig,
		"signature_linux":   linuxSig,
		"update_public_key": GetUpdatePublicKeyHex(),
		"download_windows":  "/api/agent/download/windows",
		"download_linux":    "/api/agent/download/linux",
	})
}

func getBinaryChecksum(platform string) string {
	var filename string
	if platform == "windows" {
		filename = "gnnwatchtower-agent.exe"
	} else {
		filename = "gnnwatchtower-agent"
	}

	var paths []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		paths = append(paths, filepath.Join(exeDir, "bin", filename), filepath.Join(exeDir, filename))
	}
	paths = append(paths,
		"/opt/gnnwatchtower/bin/"+filename,
		"./bin/"+filename,
		"../bin/"+filename,
		filename,
	)

	for _, p := range paths {
		if data, err := os.ReadFile(p); err == nil && len(data) > 10000 {
			h := sha256.Sum256(data)
			return hex.EncodeToString(h[:])
		}
	}
	return ""
}

// GenerateLinuxAgentScript outputs bash script for 1-click curl install on Ubuntu/Debian
func GenerateLinuxAgentScript(c *gin.Context) {
	if c.Request.TLS == nil {
		c.JSON(426, gin.H{"error": "Ajan kurulumu için doğrulanmış HTTPS gereklidir"})
		return
	}
	scheme := "https"

	rawHost := c.Request.Host
	cleanHost := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == ':' || r == '-' || r == '[' || r == ']' {
			return r
		}
		return -1
	}, rawHost)
	if cleanHost == "" || cleanHost != rawHost {
		c.JSON(400, gin.H{"error": "Geçersiz sunucu adresi"})
		return
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, cleanHost)

	var enrollKey string
	if database.DB != nil {
		_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'agent_enrollment_key'").Scan(&enrollKey)
	}

	cleanEnrollKey := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return -1
	}, enrollKey)

	enrollFlag := ""
	if cleanEnrollKey != "" {
		enrollFlag = fmt.Sprintf(" -enroll-key '%s'", cleanEnrollKey)
	}

	script := fmt.Sprintf(`#!/usr/bin/env bash
# ==============================================================================
# GNNwatchtower Telemetry Agent Installer (Linux / Ubuntu / Debian)
# Enterprise Zero-Touch Auto-Enrollment
# ==============================================================================
set -euo pipefail

SERVER_URL='%s'
INSTALL_DIR="/opt/gnnwatchtower-agent"
BIN_TARGET="$INSTALL_DIR/gnnwatchtower-agent"

echo "[GNNwatchtower] Kurumsal Linux Ajan kurulumu baslatiliyor..."

# Root kontrolu
if [ "$EUID" -ne 0 ]; then
    echo "[HATA] Lutfen kurulumu root veya 'sudo' ile calistiriniz."
    exit 1
fi

mkdir -p "$INSTALL_DIR"
cd "$INSTALL_DIR"
chmod 700 "$INSTALL_DIR"
CERT_TMP=$(mktemp "$INSTALL_DIR/.trust-XXXXXX")
trap 'rm -f "$CERT_TMP" "$BIN_TARGET.tmp"' EXIT
printf '__WT_CERT_B64__' | base64 -d > "$CERT_TMP"


echo "[GNNwatchtower] Ajan ikili dosyasi indiriliyor..."
rm -f "$BIN_TARGET.tmp"
if ! curl --cacert "$CERT_TMP" --proto '=https' --proto-redir '=https' -fsS "$SERVER_URL/api/agent/download/linux" -o "$BIN_TARGET.tmp"; then
    echo "[HATA] Ajan dosyasi sunucudan indirilemedi! Lutfen sunucu erisimini kontrol ediniz."
    exit 1
fi

echo '__WT_SHA__  '"$BIN_TARGET.tmp" | sha256sum -c -
if [ -s "$INSTALL_DIR/signer.pub" ] && [ "$(tr -d '\r\n' < "$INSTALL_DIR/signer.pub")" != '__WT_SIGNER__' ]; then
    echo "[HATA] Mevcut imza anahtari farkli; otomatik degistirilmedi."; exit 1
fi
install -m 600 "$CERT_TMP" "$INSTALL_DIR/server-cert.pem"
printf '__WT_SIGNER__' > "$INSTALL_DIR/signer.pub"
chmod 600 "$INSTALL_DIR/signer.pub"
# Eski calisan ajani durdur
if command -v systemctl >/dev/null 2>&1; then
    systemctl stop gnnwatchtower-agent.service 2>/dev/null || true
fi
sleep 1

chmod 755 "$BIN_TARGET.tmp"
mv -f "$BIN_TARGET.tmp" "$BIN_TARGET"

echo "[GNNwatchtower] Sistem servisi yapilandiriliyor ve baslatiliyor..."
"$BIN_TARGET" -service install -server "$SERVER_URL"%s
"$BIN_TARGET" -service start

echo "[GNNwatchtower] Ajan basariyla kuruldu, otomatik olarak kaydoldu (Auto-Enrollment) ve aktif calisiyor!"
`, serverURL, enrollFlag)

	completeAgentInstaller(c, script, "linux")
}

// GenerateWindowsAgentScript outputs enterprise powershell script for Windows Server
func GenerateWindowsAgentScript(c *gin.Context) {
	if c.Request.TLS == nil {
		c.JSON(426, gin.H{"error": "Ajan kurulumu için doğrulanmış HTTPS gereklidir"})
		return
	}
	scheme := "https"

	rawHost := c.Request.Host
	cleanHost := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == ':' || r == '-' || r == '[' || r == ']' {
			return r
		}
		return -1
	}, rawHost)
	if cleanHost == "" || cleanHost != rawHost {
		c.JSON(400, gin.H{"error": "Geçersiz sunucu adresi"})
		return
	}
	serverURL := fmt.Sprintf("%s://%s", scheme, cleanHost)

	var enrollKey string
	if database.DB != nil {
		_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key = 'agent_enrollment_key'").Scan(&enrollKey)
	}

	cleanEnrollKey := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		return -1
	}, enrollKey)

	enrollFlag := ""
	if cleanEnrollKey != "" {
		enrollFlag = fmt.Sprintf(" -enroll-key '%s'", cleanEnrollKey)
	}

	ps1 := fmt.Sprintf(`$ErrorActionPreference = "Stop"

# Administrator yetki kontrolu
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Host "[HATA] Windows Ajan kurulumu Yonetici olarak calistirilmalidir (Run PowerShell as Administrator)!" -ForegroundColor Red
    return
}

Write-Host "[GNNwatchtower] Windows Kurumsal Ajan kurulumu baslatiliyor..." -ForegroundColor Cyan

$serverUrl = "%s"
$baseDir = if ($env:ProgramFiles) { $env:ProgramFiles } else { "C:\Program Files" }
$installDir = Join-Path $baseDir "GNNwatchtower-Agent"
$agentExe = "$installDir\gnnwatchtower-agent.exe"
$agentTmp = "$installDir\gnnwatchtower-agent.tmp"


if (!(Test-Path -Path $installDir)) {
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
}

Write-Host "[GNNwatchtower] Ajan ikili dosyasi indiriliyor..."
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    if (-not ('WatchtowerPinnedDownload' -as [type])) {
        Add-Type -TypeDefinition @'
using System;
using System.IO;
using System.Net;
using System.Net.Security;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
public static class WatchtowerPinnedDownload {
 public static void Download(string address, string destination, string fingerprint) {
  ServicePointManager.SecurityProtocol |= (SecurityProtocolType)3072;
  var uri = new Uri(address);
  if(uri.Scheme != "https") throw new Exception("HTTPS required");
  var request = (HttpWebRequest)WebRequest.Create(uri);
  request.AllowAutoRedirect = false; request.Proxy = null; request.Timeout = 15000; request.ReadWriteTimeout = 15000;
  request.ServerCertificateValidationCallback = (sender, certificate, chain, errors) => {
   if(certificate == null || (errors & (SslPolicyErrors.RemoteCertificateNameMismatch | SslPolicyErrors.RemoteCertificateNotAvailable)) != 0) return false;
   using(var sha = SHA256.Create()) {
    var hash = BitConverter.ToString(sha.ComputeHash(certificate.GetRawCertData())).Replace("-", "");
    var cert = new X509Certificate2(certificate);
    return String.Equals(hash, fingerprint, StringComparison.OrdinalIgnoreCase) && DateTime.UtcNow >= cert.NotBefore.ToUniversalTime() && DateTime.UtcNow <= cert.NotAfter.ToUniversalTime();
   }
  };
  using(var response = (HttpWebResponse)request.GetResponse()) {
   if(response.StatusCode != HttpStatusCode.OK) throw new Exception("Download failed");
   using(var input = response.GetResponseStream()) using(var output = File.Create(destination)) input.CopyTo(output);
  }
 }
}
'@
    }
    [WatchtowerPinnedDownload]::Download("$serverUrl/api/agent/download/windows", $agentTmp, '__WT_CERT_FP__')
} catch {
    Write-Host "[HATA] Windows Ajan ikili dosyasi indirilemedi! Detay: $($_.Exception.Message)" -ForegroundColor Red
    return
}

if ((Get-Item $agentTmp).Length -lt 50000) {
    Remove-Item $agentTmp -Force -ErrorAction SilentlyContinue
    Write-Host "[HATA] Indirilen dosya boyutu gecersiz." -ForegroundColor Red
    return
}

if ((Get-FileHash -Path $agentTmp -Algorithm SHA256).Hash.ToLowerInvariant() -ne '__WT_SHA__') { throw 'Ajan dosyasi dogrulanamadi' }
$signerPath = "$installDir\signer.pub"
if ((Test-Path $signerPath) -and ((Get-Content $signerPath -Raw).Trim() -ne '__WT_SIGNER__')) { throw 'Mevcut imza anahtari farkli; otomatik degistirilmedi' }
[IO.File]::WriteAllBytes("$installDir\server-cert.pem", [Convert]::FromBase64String('__WT_CERT_B64__'))
[IO.File]::WriteAllText($signerPath, '__WT_SIGNER__')
& icacls.exe $signerPath /inheritance:r /grant:r "*S-1-5-18:(F)" /grant:r "*S-1-5-32-544:(F)" | Out-Null
# Calisan eski ajani durdur
try {
    if (Test-Path $agentExe) {
        & "$agentExe" -service stop 2>$null
    }
} catch {}
Stop-Process -Name "gnnwatchtower-agent" -Force -ErrorAction SilentlyContinue
Start-Sleep -Seconds 1

Move-Item -Path $agentTmp -Destination $agentExe -Force

Write-Host "[GNNwatchtower] Windows hizmeti yapilandiriliyor..."
if (-not (Get-Service -Name 'GNNwatchtowerAgent' -ErrorAction SilentlyContinue)) {
    & "$agentExe" -service install -server "$serverUrl"%s
    if ($LASTEXITCODE -ne 0) { throw 'Windows hizmeti kurulamadi' }
}
& "$agentExe" -service start -server "$serverUrl"%s
if ($LASTEXITCODE -ne 0) { throw 'Windows hizmeti baslatilamadi' }

Write-Host "[GNNwatchtower] Windows Ajan basariyla kuruldu, otomatik olarak kaydoldu (Auto-Enrollment) ve baslatildi!" -ForegroundColor Green
Write-Host ""
Write-Host "[BILGI] Hizmet durumunu izlemek ve ag/port erisimini test etmek icin:" -ForegroundColor Cyan
Write-Host "        & '$agentExe' -diag" -ForegroundColor Yellow
`, serverURL, enrollFlag, enrollFlag)

	completeAgentInstaller(c, ps1, "windows")
}

// DownloadAgentBinary serves the agent binary
func DownloadAgentBinary(c *gin.Context) {
	platform := strings.ToLower(strings.TrimSpace(c.Param("platform")))
	var filename string
	switch platform {
	case "windows":
		filename = "gnnwatchtower-agent.exe"
	case "linux":
		filename = "gnnwatchtower-agent"
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Desteklenmeyen ajan platformu (yalnızca linux veya windows)"})
		return
	}

	var paths []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		paths = append(paths, filepath.Join(exeDir, "bin", filename), filepath.Join(exeDir, filename))
	}
	paths = append(paths,
		"/opt/gnnwatchtower/bin/"+filename,
		"./bin/"+filename,
		"../bin/"+filename,
		filename,
	)

	var foundPath string
	for _, p := range paths {
		if f, err := os.Stat(p); err == nil && !f.IsDir() && f.Size() > 10000 {
			foundPath = p
			break
		}
	}

	if foundPath == "" {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "Ajan ikili dosyası henüz oluşturulmadı. Lütfen sunucuda 'update.sh' çalıştırınız.",
		})
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))
	c.Header("Content-Type", "application/octet-stream")
	c.File(foundPath)
}

// checkGatewayHealth tests default gateway reachability and ping latency
func checkGatewayHealth() gin.H {
	var ip string
	if database.DB != nil {
		_ = database.DB.QueryRow("SELECT value FROM system_settings WHERE key='default_gateway'").Scan(&ip)
	}
	if !models.ValidIP(ip) {
		return gin.H{"status": "unknown", "ip": nil, "latency_ms": nil}
	}
	online, rtt, err := monitor.ProbeICMP(ip, time.Second)
	status := "offline"
	if err != nil {
		status = "unknown"
	} else if online {
		status = "online"
	}
	return gin.H{"ip": ip, "status": status, "latency_ms": rtt}
}

// GetGatewayHealth returns live gateway status
func GetGatewayHealth(c *gin.Context) {
	c.JSON(http.StatusOK, checkGatewayHealth())
}

// GetDeviceTelemetry returns real time-series metrics for a device
func GetDeviceTelemetry(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database not ready"})
		return
	}

	idStr := c.Param("id")
	devID, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Geçersiz cihaz ID"})
		return
	}

	if !requireServerMode(c, devID) {
		return
	}
	if raw := c.Query("hours"); raw != "" {
		hours, convErr := strconv.Atoi(raw)
		if convErr != nil || hours < 1 || hours > 720 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Geçmiş aralığı 1 ile 720 saat arasında olmalıdır"})
			return
		}
		points, bucket, histErr := telemetryHistory(devID, hours)
		if histErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Ölçüm geçmişi okunamadı"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"device_id": devID, "metrics": points, "bucket_seconds": bucket})
		return
	}
	rows, err := database.DB.Query(`
		SELECT cpu_usage_pct, ram_usage_pct, disk_usage_pct, temperature_celsius, net_rx_kbps, net_tx_kbps, recorded_at
		FROM system_metrics
		WHERE device_id = $1
		ORDER BY recorded_at DESC
		LIMIT 24
	`, devID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	defer rows.Close()

	points := []gin.H{}
	for rows.Next() {
		var cpu, ram, disk, temp, netRx, netTx sql.NullFloat64
		var recordedAt time.Time
		if err := rows.Scan(&cpu, &ram, &disk, &temp, &netRx, &netTx, &recordedAt); err == nil {
			points = append(points, gin.H{
				"cpu":         telemetryNumber(cpu),
				"ram":         telemetryNumber(ram),
				"disk":        telemetryNumber(disk),
				"temp":        telemetryNumber(temp),
				"net_rx":      telemetryNumber(netRx),
				"net_tx":      telemetryNumber(netTx),
				"recorded_at": recordedAt.UTC().Format(time.RFC3339),
			})
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"device_id": devID,
		"metrics":   points,
	})
}
