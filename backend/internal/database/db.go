package database

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gnnwatchtower/internal/version"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var (
	DB                    *sql.DB
	BootstrapPasswordPath = "./data/initial_admin_password.txt"
	// WriteLock serializes SQLite write transactions to eliminate driver-level SQLITE_BUSY contention
	WriteLock sync.Mutex
)

// WithWriteLock executes fn holding WriteLock to serialize database mutations.
// Invariant: Do not nest WithWriteLock calls, and never perform network I/O or sleep inside fn.
func WithWriteLock(fn func() error) error {
	WriteLock.Lock()
	defer WriteLock.Unlock()
	return fn()
}

// InitDB initializes SQLite database with WAL mode and runs table migrations
func InitDB(dbPath string) (*sql.DB, error) {
	if dbPath == "" {
		dbPath = getEnv("DB_PATH", "./data/gnnwatchtower.db")
	}

	dir := filepath.Dir(dbPath)
	BootstrapPasswordPath = filepath.Join(dir, "initial_admin_password.txt")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}

	// Driver applies connection-local settings on every newly opened connection.
	separator := "?"
	if strings.Contains(dbPath, "?") {
		separator = "&"
	}
	params := url.Values{}
	for _, pragma := range []string{"journal_mode(WAL)", "busy_timeout(10000)", "synchronous(NORMAL)", "foreign_keys(ON)", "temp_store(MEMORY)"} {
		params.Add("_pragma", pragma)
	}
	db, err := sql.Open("sqlite", dbPath+separator+params.Encode())
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping sqlite database: %w", err)
	}

	// WAL mode enables concurrent readers while writers wait with busy_timeout.
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(1 * time.Hour)
	db.SetConnMaxIdleTime(15 * time.Minute)

	DB = db
	log.Printf("[GNNwatchtower DB] SQLite initialized at %s (High-Concurrency WAL Mode)", dbPath)

	if err := migrateSchema(db); err != nil {
		return nil, fmt.Errorf("failed running schema migration: %w", err)
	}

	return db, nil
}

func migrateSchema(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT DEFAULT 'admin',
		must_change_password INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS devices (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		ip_address TEXT UNIQUE NOT NULL,
		mac_address TEXT,
		device_type TEXT DEFAULT 'other',
		os_version TEXT,
		purpose TEXT,
		location TEXT,
		operator_notes TEXT,
		is_agent_installed INTEGER DEFAULT 0,
		agent_token TEXT UNIQUE,
		agent_version TEXT DEFAULT 'unknown',
		agent_upgrade_status TEXT DEFAULT 'none',
		agent_upgrade_target TEXT DEFAULT '',
		agent_upgrade_error TEXT DEFAULT '',
		agent_last_upgrade_at DATETIME,
		machine_uuid TEXT DEFAULT '',
		monitoring_profile TEXT DEFAULT 'active',
		check_interval_seconds INTEGER DEFAULT 15,
		status TEXT DEFAULT 'unknown',
		last_seen_at DATETIME,
		last_status_change_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		response_time_ms INTEGER DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS services_monitored (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		check_type TEXT DEFAULT 'tcp_port',
		target_port INTEGER,
		target_path TEXT,
		expected_status_code INTEGER DEFAULT 200,
		status TEXT DEFAULT 'unknown',
		response_time_ms INTEGER DEFAULT 0,
		last_check_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS downtime_incidents (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		started_at DATETIME NOT NULL,
		resolved_at DATETIME,
		duration_seconds INTEGER,
		classified_cause TEXT DEFAULT 'unclassified',
		auto_detection_hypothesis TEXT,
		operator_confirmed INTEGER DEFAULT 0,
		operator_notes TEXT,
		classified_by TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS system_metrics (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		cpu_usage_pct REAL,
		ram_usage_pct REAL,
		disk_usage_pct REAL,
		temperature_celsius REAL,
		net_rx_kbps REAL DEFAULT 0,
		net_tx_kbps REAL DEFAULT 0,
		recorded_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS alert_channels (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		config_json TEXT NOT NULL DEFAULT '{}',
		is_enabled INTEGER DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS system_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		description TEXT,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	-- Operator actions and monitoring alerts, shown to administrators
	CREATE TABLE IF NOT EXISTS activity_log (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT ''
	);

	-- Sustained threshold breaches per device metric
	CREATE TABLE IF NOT EXISTS resource_alerts (
		device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
		metric TEXT NOT NULL,
		breached_at DATETIME NOT NULL,
		last_breach_at DATETIME NOT NULL,
		alerted INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (device_id, metric)
	);

	-- Default configuration values for MSP deployment
	INSERT OR IGNORE INTO system_settings (key, value, description) VALUES
	('client_company_name', 'Müşteri Altyapısı', 'Müşteri şirket adı'),
	('client_location', 'Merkez Sistem Odası', 'Müşteri lokasyonu veya şube'),
	('scan_interval_seconds', '15', 'Aktif cihazlar için genel izleme periyodu (saniye)'),
	('server_port', '3800', 'GNNwatchtower web ve servis portu'),
	('power_outage_threshold_count', '3', 'Toplu kesintide elektrik kesintisi varsayılacak eşik cihaz sayısı'),
	('cpu_alert_threshold', '95', 'CPU uyarı eşiği (yüzde, 0 kapalı)'),
	('ram_alert_threshold', '95', 'Bellek uyarı eşiği (yüzde, 0 kapalı)'),
	('disk_alert_threshold', '90', 'Disk uyarı eşiği (yüzde, 0 kapalı)'),
	('tls_warning_days', '14', 'Web sitesi sertifikası için uyarı günü (0 kapalı)'),
	('telegram_bot_token', '', 'Telegram bildirim bot anahtarı'),
	('telegram_chat_id', '', 'Telegram bildirim sohbet/kanal ID'),
	('telegram_enabled', 'false', 'Telegram bildirimleri aktif mi'),
	('discord_webhook_url', '', 'Discord kanal webhook bağlantısı'),
	('discord_enabled', 'false', 'Discord bildirimleri aktif mi'),
	('brevo_api_key', '', 'Brevo (Sendinblue) API Anahtarı'),
	('brevo_sender_email', 'alerts@gnnwatchtower.local', 'Brevo onaylı gönderici e-posta adresi'),
	('brevo_sender_name', 'GNNwatchtower Altyapı Bildirimi', 'Brevo gönderici adı'),
	('brevo_recipient_email', '', 'Bildirimlerin gönderileceği e-posta adresi'),
	('brevo_enabled', 'false', 'E-posta bildirimleri aktif mi'),
	('agent_latest_version', '0.4.18', 'En son derlenmiş resmi GNNwatchtower ajan sürümü'),
	('agent_sha256_windows', '', 'Windows ajan ikili dosyasının resmi SHA256 özeti'),
	('agent_sha256_linux', '', 'Linux ajan ikili dosyasının resmi SHA256 özeti');
	`

	if _, err := db.Exec(schema); err != nil {
		return err
	}

	// Idempotent column migrations for existing databases
	_, _ = db.Exec("ALTER TABLE system_metrics ADD COLUMN net_rx_kbps REAL DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE system_metrics ADD COLUMN net_tx_kbps REAL DEFAULT 0")

	// Idempotent column migrations for devices
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN agent_version TEXT DEFAULT 'unknown'")
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN agent_upgrade_status TEXT DEFAULT 'none'")
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN agent_upgrade_target TEXT DEFAULT ''")
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN agent_upgrade_error TEXT DEFAULT ''")
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN agent_last_upgrade_at DATETIME")
	_, _ = db.Exec("ALTER TABLE devices ADD COLUMN machine_uuid TEXT DEFAULT ''")
	_, _ = db.Exec("ALTER TABLE users ADD COLUMN must_change_password INTEGER DEFAULT 0")

	_, _ = db.Exec("ALTER TABLE services_monitored ADD COLUMN fail_count INTEGER NOT NULL DEFAULT 0")
	_, _ = db.Exec("ALTER TABLE services_monitored ADD COLUMN alerted INTEGER NOT NULL DEFAULT 0")

	if err := migrateMonitoring(db); err != nil {
		return err
	}

	// Automatically upgrade agent_latest_version to current release
	_, _ = db.Exec("UPDATE system_settings SET value = $1 WHERE key = 'agent_latest_version'", version.Get())

	// Ensure agent_enrollment_key exists in system_settings
	var enrollKey string
	_ = db.QueryRow("SELECT value FROM system_settings WHERE key = 'agent_enrollment_key'").Scan(&enrollKey)
	if enrollKey == "" {
		kBytes := make([]byte, 24)
		if _, err := rand.Read(kBytes); err != nil {
			return err
		}
		enrollKey = hex.EncodeToString(kBytes)
		_, _ = db.Exec(`
			INSERT INTO system_settings (key, value, description) 
			VALUES ('agent_enrollment_key', $1, 'Ajan ilk kayıt doğrulama gizli anahtarı')
			ON CONFLICT(key) DO UPDATE SET value = $1 WHERE value = ''
		`, enrollKey)
		log.Print("[Security] Initialized enrollment key")
	}

	// Operator decision: known bootstrap credentials only for a new, empty user table.
	// Never reset existing accounts or restore the default on restart.
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		hash, err := HashPassword("admin")
		if err != nil {
			return err
		}
		if _, err = db.Exec("INSERT INTO users(username,password_hash,role,must_change_password) VALUES('admin',?,'admin',1)", hash); err != nil {
			return err
		}
		log.Print("[Auth] Initial admin account created; password change required")
	}

	return nil
}

// HashPassword calculates secure bcrypt hash with cost 12
func HashPassword(password string) (string, error) {
	if len([]byte(password)) > 72 {
		return "", fmt.Errorf("parola 72 bayttan uzun olamaz (bcrypt sınırı)")
	}
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", fmt.Errorf("parola hash üretilemedi: %w", err)
	}
	return string(bytes), nil
}

// VerifyPassword checks candidate password against bcrypt or legacy SHA-256 hash
func VerifyPassword(password, hash string) bool {
	if strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$") {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
	}
	// Fallback only for existing legacy SHA-256 hash during migration
	h := sha256.New()
	h.Write([]byte(password + "_gnnwatchtower_salt_2026"))
	return hex.EncodeToString(h.Sum(nil)) == hash
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
