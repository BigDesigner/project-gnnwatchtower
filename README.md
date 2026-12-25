# GNNwatchtower

[![Sürüm](https://img.shields.io/badge/version-0.4.18-blue)](VERSION)
[![Go](https://img.shields.io/badge/Go-1.26.11%2B-00ADD8)](backend/go.mod)
[![Vue](https://img.shields.io/badge/Vue-3-4FC08D)](frontend/package.json)
[![SQLite](https://img.shields.io/badge/SQLite-WAL-003B57)](backend/internal/database/db.go)
[![CGO](https://img.shields.io/badge/CGO-0-555555)](Dockerfile)
[![Lisans](https://img.shields.io/badge/license-AGPL--3.0-blue)](LICENSE)

Windows/Linux sunucuları, web siteleri ve IP cihazları için Türkçe izleme paneli. Go sunucusu, gömülü Vue arayüzü ve SQLite ile tek ikili olarak çalışır.

## Kurulum

Ubuntu 22.04 / 24.04 LTS:

```bash
curl -sSL https://raw.githubusercontent.com/BigDesigner/project-gnnwatchtower/main/install.sh | sudo bash
```

Panel adresi kurulum sonunda gösterilir; normal kurulumda elle adres veya sertifika dosyası oluşturmanız gerekmez.

Yeni kurulumda kullanıcı adı **admin**, parola **admin**. İlk girişte parola değişimi zorunludur. Mevcut hesapların parolaları güncellemede değiştirilmez.

Kurulum betiği yönetici yetkisi ister; servis ayrı `gnnwatchtower` hesabıyla çalışır. Firewall kuralı eklenmez.

## Güncelleme

```bash
curl -sSL https://raw.githubusercontent.com/BigDesigner/project-gnnwatchtower/main/update.sh | sudo bash
```

Betik `main` dalını indirir, sunucuyu ve ajan ikililerini derler, mevcut veritabanı ve ayarları kullanmaya devam eder. Güncellemeden önce tutarlı bir yedek alın; geri dönüş notları [ayrıntılı belgede](docs/operations.md#sunucuyu-güncelleme-ve-yedekleme).

## Sunucu servisi

```bash
sudo systemctl status gnnwatchtower --no-pager  # Durum
sudo systemctl restart gnnwatchtower          # Yeniden başlat
sudo systemctl stop gnnwatchtower             # Durdur
sudo systemctl start gnnwatchtower            # Başlat
sudo journalctl -u gnnwatchtower -n 50 --no-pager
sudo journalctl -u gnnwatchtower -f            # Canlı günlük
```

## Ajan kurulumu ve servisleri

**Ajan Özeti > Ajan Dağıtımı** ekranından Windows/Linux ajanını ve kurulum komutunu alın. Kayıt anahtarı bu ekrandadır. Ajan kurulum betiklerinin API uçları yönetici oturumu gerektirir; kimlik doğrulamasız çağrılmaz.

### Linux

Kurulu ajanı yönetmek için:

```bash
sudo systemctl status gnnwatchtower-agent --no-pager
sudo systemctl restart gnnwatchtower-agent
sudo systemctl stop gnnwatchtower-agent
sudo systemctl start gnnwatchtower-agent
sudo journalctl -u gnnwatchtower-agent -f
```

Teşhis konsolu ve servis kaydını kaldırma:

```bash
sudo /opt/gnnwatchtower-agent/gnnwatchtower-agent -diag
sudo /opt/gnnwatchtower-agent/gnnwatchtower-agent -service uninstall
```

### Windows

Yönetici PowerShell ile; servis adı `GNNwatchtowerAgent`:

```powershell
Get-Service -Name GNNwatchtowerAgent
Restart-Service -Name GNNwatchtowerAgent
Stop-Service -Name GNNwatchtowerAgent
Start-Service -Name GNNwatchtowerAgent
Get-Content "$env:ProgramFiles\GNNwatchtower-Agent\agent.log" -Tail 50 -Wait
```

Teşhis konsolu ve servis kaydını kaldırma:

```powershell
& "$env:ProgramFiles\GNNwatchtower-Agent\gnnwatchtower-agent.exe" -diag
& "$env:ProgramFiles\GNNwatchtower-Agent\gnnwatchtower-agent.exe" -service uninstall
```

`-diag` etkileşimli konsol açar. `-service uninstall` servis kaydını kaldırır; dosyaları ve anahtarları silmez. Uzak ajan güncellemeleri **Ajan Özeti** bölümünden başlatılır.

## Docker Compose

### En kolay kurulum

Önce [Docker'ı kurup çalıştırın](https://docs.docker.com/get-docker/desktop/). Linux'ta mevcut Docker Engine ve Compose da kullanılabilir. Depoyu indirmek veya klasör değiştirmek gerekmez.

**Linux / macOS / WSL terminali:**

```bash
curl -fsSL https://raw.githubusercontent.com/BigDesigner/project-gnnwatchtower/main/docker-install.sh | bash
```

**Windows PowerShell:**

```powershell
& ([scriptblock]::Create((Invoke-WebRequest -UseBasicParsing https://raw.githubusercontent.com/BigDesigner/project-gnnwatchtower/main/docker-install.ps1).Content))
```

Betik dosyaları kullanıcı klasöründeki `gnnwatchtower` dizinine indirir, imajı derler, uygulamayı başlatır ve panel/giriş bilgilerini gösterir. Varsayılan erişim yalnızca bu bilgisayardandır: **https://localhost:3800**. İlk giriş **admin / admin**; parola değişimi zorunludur. Aynı komut güncelleme için tekrar kullanılabilir; veriler ve mevcut parola korunur. Docker kapalı/eksikse betik açıklayıcı mesajla durur; yönetici yetkisi, Docker grup üyeliği veya çalıştırma politikası otomatik değiştirilmez.

### Depoyu zaten indirdiyseniz

Depo dizininde:

```bash
cp docker.env.example .env
docker compose up -d --build
```

Panel: `https://localhost:3800`. Uzak ajanlar için ilk başlatmadan önce `.env` içindeki host adresi ve sertifika kimliklerini ayarlayın. İmaj sunucu, gömülü arayüz ve Windows/Linux ajanlarını içerir; root veya ek capability gerektirmez. [Docker erişim, güncelleme ve yedekleme](docs/docker.md).

## İzleme kapsamı

- **Ajan Özeti:** Windows/Linux erişilebilirliği, tüm yerel diskler dahil ajan ölçümleri, 30 güne kadar kullanım geçmişi ve port/servis kontrolü.
- **Web İzleme:** HTTP(S) erişilebilirliği, yanıt süresi ve SSL sertifikasının bitiş tarihi.
- **IP Cihazları:** NAS, ESXi ve ağ cihazlarında yalnızca ICMP ping.
- **Olay Günlüğü:** Kesinti, geri dönüş ve operatör sınıflandırması.
- **Yedekleme Merkezi:** Ayar, envanter ve olay kayıtlarının JSON yedeği.
- **Kullanıcılar ve İşlem Kayıtları:** Yönetici/izleyici rolleri ve yapılan değişikliklerin kaydı.

Kesinti, sessiz kalan ajan, duran servis, yüksek CPU/bellek/disk kullanımı ve yaklaşan sertifika bitişi Telegram, Discord veya e-posta ile bildirilir. [Uyarı koşulları](docs/operations.md#uyarılar).

Ağ keşfi kaldırılmıştır. NAS/ESXi izleme için ek yönetim servisi açılmaz veya ajan kurulmaz. Ping, disk/RAID sağlığını ya da cihazın kesin güç durumunu göstermez.

## Belgeler

[Kaynaktan derleme, elle ajan kurulumu, yapılandırma ve sorun giderme](docs/operations.md) · [Güvenlik ilkesi](.memory-bank/adr/0006-no-additional-attack-surface.md) · [AGPL-3.0 lisansı](LICENSE)

### Kurulum ve güncelleme

Yukarıdaki tek komutlar adres ve uygulamaya özel sertifikayı otomatik hazırlar. Paneli HTTPS adresinden açın. İlk bağlantıda tarayıcı özel sertifika uyarısı gösterebilir; sunucu konsolundaki SHA-256 parmak iziyle doğrulayın. Ajan Özeti içindeki komutlar gerekli sertifikayı taşır; ajanlarda elle sertifika veya `.env` ayarı gerekmez. Güncelleme sırasında çevrimdışı kalan eski ajanlarda paneldeki kurulum komutunu yeniden çalıştırın. [Ayrıntılar](docs/security-upgrade-0.4.13.md).
