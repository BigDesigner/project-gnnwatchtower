package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func normalizeApplianceInput(raw string) (string, bool) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "", false
	}
	if !strings.HasPrefix(val, "http://") && !strings.HasPrefix(val, "https://") {
		val = "https://" + val
	}
	u, err := url.Parse(val)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", false
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "3800")
	}
	return u.Scheme + "://" + host, true
}

// runDiagnostics executes an interactive diagnostics probe and service control console
func runDiagnostics(serverURL, token string) {
	scanner := bufio.NewScanner(os.Stdin)

	// 1. Resolve server URL
	isLocalDefault := func(u string) bool {
		return u == "" || u == "http://127.0.0.1:3800" || u == "https://127.0.0.1:3800"
	}
	targetURL := serverURL
	if isLocalDefault(targetURL) {
		if savedURL := loadServerURL(); savedURL != "" {
			targetURL = savedURL
		}
	}
	if isLocalDefault(targetURL) {
		fmt.Println("[!] GNNwatchtower Appliance adresi yapilandirilmamis.")
		fmt.Print("    Lutfen Sunucu Adresini Giriniz (Orn: https://watchtower.example:3800): ")
		if scanner.Scan() {
			if clean, ok := normalizeApplianceInput(scanner.Text()); ok {
				targetURL = clean
				saveServerURL(targetURL)
				fmt.Printf("[OK] Sunucu adresi kaydedildi: %s\n\n", targetURL)
			}
		}
	}
	if targetURL == "" {
		targetURL = "https://127.0.0.1:3800"
	}

	// 2. Resolve token
	resolvedToken := token
	if resolvedToken == "" {
		resolvedToken = loadAgentKey()
	}

	for {
		printDiagnosticReport(targetURL, resolvedToken)

		fmt.Println("----------------------------------------------------------------------")
		fmt.Println(" [1] Baglanti ve Telemetri Testini Yenile (Refresh)")
		fmt.Println(" [2] Servisi Baslat (Start Service)")
		fmt.Println(" [3] Servisi Durdur (Stop Service)")
		fmt.Println(" [4] Servisi Yeniden Baslat (Restart Service)")
		fmt.Println(" [5] Bu Exe'yi Servise Uygula / Guncelle (Update Service Binary)")
		fmt.Println(" [6] Hedef Sunucu Adresini Degistir (Change Appliance URL)")
		fmt.Println(" [7] Canli Servis Loglarini Goruntule (View Service Logs)")
		fmt.Println(" [0] Cikis (Exit)")
		fmt.Println("----------------------------------------------------------------------")
		fmt.Print(" Seciminiz [0-7]: ")

		if !scanner.Scan() {
			break
		}
		choice := strings.TrimSpace(scanner.Text())

		switch choice {
		case "1":
			resolvedToken = loadAgentKey()
			continue
		case "2":
			fmt.Println("\n[*] Servis baslatiliyor...")
			if err := startOSService(); err != nil {
				fmt.Printf("[HATA] Servis baslatilamadi: %v\n", err)
			} else {
				fmt.Println("[OK] Servis baslatildi.")
			}
			time.Sleep(1 * time.Second)
		case "3":
			fmt.Println("\n[*] Servis durduruluyor...")
			if err := stopOSService(); err != nil {
				fmt.Printf("[HATA] Servis durdurulamadi: %v\n", err)
			} else {
				fmt.Println("[OK] Servis durduruldu.")
			}
			time.Sleep(1 * time.Second)
		case "4":
			fmt.Println("\n[*] Servis yeniden baslatiliyor...")
			if err := restartOSService(); err != nil {
				fmt.Printf("[HATA] Servis yeniden baslatilamadi: %v\n", err)
			} else {
				fmt.Println("[OK] Servis basariyla yeniden baslatildi.")
			}
			time.Sleep(1 * time.Second)
		case "5":
			fmt.Println("\n[*] Calisan bu exe, sistem servisi olarak tescil ediliyor / guncelleniyor...")
			if err := updateServiceWithCurrentBinary(); err != nil {
				fmt.Printf("[HATA] Servis guncellenemedi: %v\n", err)
			} else {
				fmt.Println("[OK] Servis dosyasi guncellendi ve servis basariyla yeniden baslatildi.")
			}
			time.Sleep(2 * time.Second)
		case "6":
			fmt.Printf("\n[i] Mevcut Sunucu Adresi: %s\n", targetURL)
			fmt.Print("    Yeni Sunucu Adresini Giriniz (Orn: https://watchtower.example:3800): ")
			if scanner.Scan() {
				if cleanVal, ok := normalizeApplianceInput(scanner.Text()); ok {
					targetURL = cleanVal
					saveServerURL(targetURL)
					fmt.Printf("[OK] Yeni sunucu adresi kaydedildi ve servise yansitildi: %s\n", targetURL)
					fmt.Println("[i] Degisikligin aktif olmasi icin [4] ile servisi yeniden baslatin.")
				} else {
					fmt.Println("[HATA] Gecersiz URL bicimi.")
				}
			}
			time.Sleep(1 * time.Second)
		case "7":
			printRecentLogs()
			fmt.Print("\nDevam etmek icin Enter'a basiniz...")
			scanner.Scan()
		case "0", "q", "exit":
			return
		default:
			fmt.Println("Gecersiz secim.")
		}
	}
}

func printDiagnosticReport(serverURL, token string) {
	hostname, _ := os.Hostname()
	serviceState, isRunning := getOSServiceStatus()

	fmt.Println()
	fmt.Println("======================================================================")
	fmt.Printf("   GNNwatchtower Ajan Teshis & Durum Konsolu (v%s)\n", Version)
	fmt.Printf("   Platform: %s/%s | Cihaz: %s\n", runtime.GOOS, runtime.GOARCH, hostname)
	fmt.Println("======================================================================")

	// 1. Service Status
	stateIcon := "[!]"
	if isRunning {
		stateIcon = "[✓]"
	}
	fmt.Printf("%s Hizmet Durumu        : %s\n", stateIcon, serviceState)
	fmt.Printf("[i] Hedef Appliance URL  : %s\n", serverURL)

	// 2. Token & Key
	if token != "" {
		tokenPreview := token
		if len(tokenPreview) > 12 {
			tokenPreview = tokenPreview[:8] + "..." + tokenPreview[len(tokenPreview)-4:]
		}
		fmt.Printf("[✓] Ajan Kimlik Anahtari : Kayitli (%s)\n", tokenPreview)
	} else {
		fmt.Println("[!] Ajan Kimlik Anahtari : Henuz yok (Ilk iletisimde otomatik olusacak)")
	}

	machUUID := getMachineUUID()
	if machUUID != "" {
		fmt.Printf("[i] Makine Donanim Kimlik: %s\n", machUUID)
	}
	if _, err := os.Stat(trustPath()); err == nil {
		fmt.Printf("[✓] TLS Sertifika Guveni : Sabitli (%s)\n", trustPath())
	} else {
		fmt.Println("[!] TLS Sertifika Guveni : Yok (Sistem CA veya imzali gecis bekleniyor)")
	}
	if loadSignerKey() != nil {
		fmt.Printf("[✓] Ed25519 Imza Anahtari: Kayitli (%s)\n", getSignerKeyPath())
	} else {
		fmt.Println("[!] Ed25519 Imza Anahtari: Yok (Paneldeki kurulum komutuyla yuklenmeli)")
	}

	// 3. TCP Port Probe (Check Firewall / Port 3800)
	u, err := url.Parse(serverURL)
	targetHost := "127.0.0.1"
	targetPort := "3800"
	if err == nil {
		if h := u.Hostname(); h != "" {
			targetHost = h
		}
		if p := u.Port(); p != "" {
			targetPort = p
		} else if u.Scheme == "https" {
			targetPort = "443"
		} else {
			targetPort = "3800"
		}
	}
	targetAddr := net.JoinHostPort(targetHost, targetPort)

	startProbe := time.Now()
	conn, dialErr := net.DialTimeout("tcp", targetAddr, 3*time.Second)
	latency := time.Since(startProbe)

	if dialErr != nil {
		fmt.Printf("[✗] Ag / Port Erisimi     : BASARISIZ! -> %s ulasilamiyor (%v)\n", targetAddr, dialErr)
		fmt.Println("    ------------------------------------------------------------------")
		fmt.Printf("    [!] HATA TESPITI: Ajan, hedef sunucuya (%s) erisemiyor!\n", targetAddr)
		fmt.Println("    [!] OLASI NEDENLER:")
		fmt.Println("        1. Windows Guvenlik Duvari (Firewall) giden 3800 portunu engelliyor.")
		fmt.Println("        2. Sunucu tarafinda 3800 portu dinlenmiyor veya sunucu kapali.")
		fmt.Println("        3. Sirket router/switch/XDR erisimi blokluyor.")
		fmt.Println("    ------------------------------------------------------------------")
	} else {
		_ = conn.Close()
		fmt.Printf("[✓] Ag / Port Erisimi     : BASARILI (%s acik - Gecikme: %v)\n", targetAddr, latency.Round(time.Millisecond))
	}

	// 4. API Health Endpoint Probe
	healthURL := fmt.Sprintf("%s/api/health", strings.TrimRight(serverURL, "/"))
	client := &http.Client{Transport: tlsOnlyTransport{}, CheckRedirect: sameAgentOrigin, Timeout: 4 * time.Second}
	hResp, hErr := client.Get(healthURL)
	if hErr != nil {
		fmt.Printf("[✗] REST API Saglik Kontrol: HATA (%v)\n", hErr)
	} else {
		defer hResp.Body.Close()
		if hResp.StatusCode == http.StatusOK {
			fmt.Printf("[✓] REST API Saglik Kontrol: AKTIF (HTTP 200 OK)\n")
		} else {
			fmt.Printf("[!] REST API Saglik Kontrol: HTTP %d Yaniti Alindi\n", hResp.StatusCode)
		}
	}

	// 5. Live OS Hardware Telemetry Snapshot
	m := getSystemMetrics()
	fmt.Printf("[✓] Canli Donanim Verisi : CPU: %s | RAM: %s | Disk: %s | Ag: ↓%s ↑%s | Sicaklik: %s\n",
		measuredText(m.CPUUsagePct, "%"), measuredText(m.RAMUsagePct, "%"), measuredText(m.DiskUsagePct, "%"),
		measuredText(m.NetRxKBps, " KB/s"), measuredText(m.NetTxKBps, " KB/s"), measuredText(m.TempCelsius, "°C"))
	for _, d := range m.Disks {
		fmt.Printf("    Disk %-20s : %0.1f%% dolu (%0.1f GB)\n", d.Mount, d.UsedPct, float64(d.TotalBytes)/(1<<30))
	}

	// 6. Test Heartbeat Delivery
	if token != "" && dialErr == nil {
		fmt.Print("[*] Merkeze test heartbeat gonderiliyor... ")
		resp, _ := sendHeartbeat(serverURL, token, hostname)
		if resp != nil && resp.Status == "ok" {
			fmt.Println("ONAYLANDI (HTTP 200 OK - Telemetri Kaydedildi)")
		} else {
			fmt.Println("TAMAMLANDI")
		}
	}
}

func printRecentLogs() {
	logPaths := []string{
		filepath.Join(getAgentDir(), "agent.log"),
		"agent.log",
	}
	if exe, err := os.Executable(); err == nil {
		logPaths = append(logPaths, filepath.Join(filepath.Dir(exe), "agent.log"))
	}

	var foundPath string
	var data []byte
	for _, lp := range logPaths {
		if d, e := os.ReadFile(lp); e == nil && len(d) > 0 {
			foundPath = lp
			data = d
			break
		}
	}

	fmt.Println("\n======================================================================")
	if foundPath == "" {
		fmt.Println(" [!] Henuz olusturulmus 'agent.log' kaydi bulunamadi.")
		fmt.Println("     Servis calisirken loglar otomatik olarak bu dosyaya yazilir.")
		fmt.Println("======================================================================")
		return
	}

	fmt.Printf(" [i] Son Ajan Loglari (%s):\n", foundPath)
	fmt.Println("----------------------------------------------------------------------")
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	start := 0
	if len(lines) > 20 {
		start = len(lines) - 20
	}
	for _, l := range lines[start:] {
		fmt.Println("  " + l)
	}
	fmt.Println("======================================================================")
}
