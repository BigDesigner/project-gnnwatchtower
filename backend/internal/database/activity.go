package database

import "log"

// LogActivity records an operator action or monitoring alert.
// It takes WriteLock, so never call it from inside WithWriteLock.
func LogActivity(actor, action, target, detail string) {
	if DB == nil {
		return
	}
	limit := func(s string, n int) string {
		if r := []rune(s); len(r) > n {
			return string(r[:n])
		}
		return s
	}
	err := WithWriteLock(func() error {
		_, e := DB.Exec(`INSERT INTO activity_log(actor,action,target,detail) VALUES(?,?,?,?)`, limit(actor, 64), limit(action, 128), limit(target, 256), limit(detail, 1024))
		return e
	})
	if err != nil {
		log.Printf("[Activity] Record could not be saved: %v", err)
	}
}

// Setting returns a stored configuration value, or an empty string.
func Setting(key string) string {
	var value string
	if DB != nil {
		_ = DB.QueryRow(`SELECT value FROM system_settings WHERE key=?`, key).Scan(&value)
	}
	return value
}
