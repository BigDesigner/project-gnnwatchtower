# Ayrıntılı kullanım ve işletim notları

Günlük kurulum, güncelleme ve servis komutları için [README](../README.md) dosyasına bakın.


GNNwatchtower; Windows/Linux sunucularını, web sitelerini ve IP cihazlarının erişilebilirliğini tek panelden izler. Arayüz Türkçedir. Sunucu, Vue arayüzünü ve SQLite veritabanı sürücüsünü içeren tek bir Go ikilisi olarak çalışır. Ayrı bir veritabanı servisi gerekmez.

## İzleme kapsamı

| Bölüm | İzlenen kayıtlar | Toplanan bilgi |
|---|---|---|
| Genel Bakış | Tüm kategoriler | Kayıt sayıları, güncel erişilebilirlik, açık olaylar ve ajan verisinin güncelliği |
| Ajan Özeti | Windows ve Linux sunucuları | Erişilebilirlik; ajan varsa CPU, bellek, disk doluluğu ve mevcut diğer ölçümler |
| Web İzleme | HTTP(S) adresleri | HTTP sonucu, yanıt süresi, erişilebilirlik ve SSL sertifikasının bitiş tarihi |
| IP Cihazları | NAS, ESXi, ağ anahtarı, yönlendirici ve diğer IP hedefleri | Yalnızca ICMP ping, ölçülebilen yanıt süresi ve son kontrol zamanı |
| Olay Günlüğü | Kesinti ve geri dönüş kayıtları | Başlangıç, bitiş, süre ve operatör sınıflandırması |
| Yedekleme Merkezi | Yapılandırma ve envanter | JSON dışa aktarma ve geri yükleme (en fazla 50 MB) |
| Kullanıcılar | Panel hesapları | Yönetici ve izleyici rolleri |
| İşlem Kayıtları | Operatör işlemleri ve sistem uyarıları | Kim, ne zaman, neyi değiştirdi; 365 gün saklanır |

Cihazlar elle eklenir. Ağ keşfi ve alt ağ taraması kaldırılmıştır. Ajan dağıtımı ve ajan güncelleme işlemleri **Ajan Özeti** bölümündedir.

### Uyarılar

| Uyarı | Koşul |
|---|---|
| Kesinti | Art arda 3 zamanlanmış kontrolde yanıt yok. Güncel ajan raporu varsa sunucu erişilebilir sayılır |
| Ajan sessiz | Sunucu ping'e yanıt veriyor, ajan 5 dakikadan uzun süredir rapor göndermiyor |
| Servis kesintisi | Sunucu erişilebilir, izlenen port veya HTTP servisi art arda 3 kontrolde yanıtsız |
| CPU / bellek / disk | Kullanım en az 5 dakika eşiğin üzerinde (varsayılan 95 / 95 / 90); eşiğin 5 puan altında düzelir |
| Web sitesi sertifikası | Bitişe 14 gün ve 3 gün kala |
| Yedekleme, panel sertifikası | Gece yedeği alınamadığında; sertifika yenilendiğinde veya yenilenemediğinde |

Eşikler **Sistem Ayarları > Uyarı Eşikleri** ekranından değişir; 0 değeri uyarıyı kapatır. Web sitelerinde 404, 410 ve 5xx yanıtları kesinti sayılır; 401, 403 ve 429 sitenin çalıştığını gösterir.

### Roller

**Yönetici** her işlemi yapar. **İzleyici** durumu, ölçümleri ve olayları görür; ayarları, anahtarları, kurulum betiklerini ve yedekleri göremez, değişiklik yapamaz. Yeni hesap ilk girişte geçici parolasını değiştirir. `admin` hesabı silinemez, çünkü konsoldan parola kurtarma (`-reset-admin`) bu hesabı kullanır.

### Güvenlik sınırı

İzleme için ek saldırı yüzeyi oluşturulmaması projenin temel kuralıdır. NAS ve ESXi cihazlarında SNMP, SSH, vSphere/DSM API, IPMI veya başka bir yönetim servisi açılmaz; bu cihazlara ajan kurulmaz. Mevcut bir servisin açık olması, ona yeni erişim veya kimlik bilgisi tanımlamak için tek başına yeterli değildir.

Ping yanıtı cihazın disk, RAID veya güç sağlığını göstermez. Yanıt alınamaması da cihazın kapalı olduğunu kanıtlamaz; ağ kesintisi veya ICMP filtrelemesi söz konusu olabilir. İzin verilen yöntemle alınamayan veri, arayüzde mevcut değil olarak gösterilir. Ayrıntılar: [güvenlik kararı](../.memory-bank/adr/0006-no-additional-attack-surface.md).

## Sunucu kurulumu

### Ubuntu ve systemd

Kurulum betiği Ubuntu 22.04 / 24.04 LTS için hazırlanmıştır. Depoyu indirip betiği inceleyerek çalıştırın:

```bash
git clone https://github.com/BigDesigner/project-gnnwatchtower.git
cd project-gnnwatchtower
sudo bash install.sh
```

Betik sunucuyu `/opt/gnnwatchtower` altına yerleştirir, `gnnwatchtower.service` servisini oluşturur ve başlatır. Sunucu ve ajan ikililerini kaynaktan derler; gerekli derleme paketlerini kurabilir.

Betik kurulum için root yetkisi ister; servis ayrı `gnnwatchtower` hesabıyla çalışır. Firewall kuralı eklenmez. Yönetim panelini internete doğrudan açmayın.

Panel adresi `https://SUNUCU_IP:3800` biçimindedir ve kurulum sonunda gösterilir. İlk kullanıcı `admin`, ilk parola `admin` olarak oluşturulur; ilk girişte değiştirilmesi zorunludur.

### Docker Compose

Güncel paketleme, erişim, kalıcılık ve yedekleme komutları için [Docker belgesini](docker.md) kullanın. Konteyner root veya NET_ADMIN ile çalışmaz; ajan ikilileri imaja dahildir.

### Yapılandırma ve dosyalar

| Konum / değişken | Açıklama |
|---|---|
| `/opt/gnnwatchtower/gnnwatchtower` | Sunucu ikilisi |
| `/opt/gnnwatchtower/.env` | systemd kurulumunun ortam dosyası |
| `/opt/gnnwatchtower/data/gnnwatchtower.db` | SQLite veritabanı |
| `/opt/gnnwatchtower/backups/` | Otomatik ve güncelleme öncesi yedekler |
| `/opt/gnnwatchtower/bin/` | İndirilebilir Linux ve Windows ajan ikilileri |
| `SERVER_PORT` | Sunucu portu; varsayılan 3800 |
| `DB_PATH` | Veritabanının dosya yolu |
| `BIND_ADDRESS` | Dinlenen adres; varsayılan 127.0.0.1 |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | Kurumunuzun sertifikası; boşsa sunucu kendi sertifikasını üretir |
| `TLS_HOSTS` | Üretilen sertifikaya eklenecek ek IP adresleri ve alan adları |

Sunucu tek başına başlatıldığında `.env` dosyasını kendiliğinden okumaz. systemd birimi bunu `EnvironmentFile` ile yükler; diğer çalıştırma biçimlerinde değişkenleri süreç ortamına aktarın. TLS örneklerinde kullanılan sertifikanın istemciler tarafından doğrulanabilmesi gerekir; sertifika doğrulamasını kapatmayın.

Sunucunun kendi ürettiği sertifika, bitişine 30 gün kala aynı anahtar ve adreslerle otomatik yenilenir. Ajanlar yeni sertifikayı imzalı güven yenilemesiyle kendiliğinden kabul eder; tarayıcı bir kez daha onay isteyebilir. Sizin sağladığınız sertifika değiştirilmez, bitişine 14 gün kala uyarı gönderilir.

## Sunucu servisi

Bu komutlar Ubuntu/systemd kurulumu içindir:

```bash
sudo systemctl status gnnwatchtower.service --no-pager
sudo systemctl start gnnwatchtower.service
sudo systemctl stop gnnwatchtower.service
sudo systemctl restart gnnwatchtower.service
sudo journalctl -u gnnwatchtower.service -n 50 --no-pager
sudo journalctl -u gnnwatchtower.service -f
```

Docker kurulumunda:

```bash
docker compose ps
docker compose logs --tail=50 -f watchtower
docker compose restart watchtower
```

## Windows ve Linux ajanları

Ajanı yalnızca mevcut ajan politikasının izin verdiği Windows/Linux sunucularında kullanın. Örnekler NAS ve ESXi cihazları için değildir. Ajan merkeze HTTPS istekleri gönderir; uç noktada gelen bağlantı kabul eden yeni bir izleme portu açmaz. Bu özellik tek başına kurulumun risksiz olduğu anlamına gelmez.

**Ajan Özeti > Ajan Dağıtımı** üzerinden ilgili ikiliyi indirin ve kayıt anahtarını alın. `/api/agent/install/linux` ve `/api/agent/install/windows` betik uçları yönetici oturumu gerektirir; kimlik doğrulamasız `curl | bash` veya PowerShell çağrılarıyla kullanılamaz.

Aşağıdaki `https://watchtower.example.com:3800` adresini mevcut panelinizin adresiyle, `KAYIT_ANAHTARI` değerini paneldeki anahtarla değiştirin. Örnekler doğrulanabilir HTTPS kullanan bir kurulum içindir. Kayıt anahtarı gizlidir; komut geçmişine, süreç argümanlarına ve dağıtım günlüklerine girebilir. Komutları anahtar içermiyormuş gibi paylaşmayın.

### Linux ajanını kurma

İndirilen Linux ikilisinin bulunduğu dizinde:

```bash
sudo install -d -m 0755 /opt/gnnwatchtower-agent
sudo install -m 0755 ./gnnwatchtower-agent /opt/gnnwatchtower-agent/gnnwatchtower-agent
sudo /opt/gnnwatchtower-agent/gnnwatchtower-agent -service install \
  -server "https://watchtower.example.com:3800" \
  -enroll-key "KAYIT_ANAHTARI"
```

Linux'ta `-service install` systemd birimini oluşturur, etkinleştirir ve servisi başlatır. Yönetim ve günlük komutları:

```bash
sudo systemctl status gnnwatchtower-agent.service --no-pager
sudo systemctl start gnnwatchtower-agent.service
sudo systemctl stop gnnwatchtower-agent.service
sudo systemctl restart gnnwatchtower-agent.service
sudo journalctl -u gnnwatchtower-agent.service -n 50 --no-pager
sudo journalctl -u gnnwatchtower-agent.service -f
```

### Windows ajanını kurma

İndirilen Windows ikilisinin bulunduğu dizinde **yönetici PowerShell** açın:

```powershell
.\gnnwatchtower-agent.exe -service install -server "https://watchtower.example.com:3800" -enroll-key "KAYIT_ANAHTARI"
Start-Service -Name GNNwatchtowerAgent
Get-Service -Name GNNwatchtowerAgent
```

Windows servisinin gerçek adı `GNNwatchtowerAgent`, görünen adı `GNNwatchtower Telemetry Agent` şeklindedir. Dosya `$env:ProgramFiles\GNNwatchtower-Agent` altına kopyalanır. Windows'ta kurulum komutundan sonra servis ayrıca başlatılır.

```powershell
Get-Service -Name GNNwatchtowerAgent
Start-Service -Name GNNwatchtowerAgent
Stop-Service -Name GNNwatchtowerAgent
Restart-Service -Name GNNwatchtowerAgent
Get-Content -Path "$env:ProgramFiles\GNNwatchtower-Agent\agent.log" -Tail 50 -Wait
```

### Ajan komutları ve yerel dosyalar

Her iki platformda ajan ikilisi şu servis işlemlerini destekler: `-service install`, `start`, `stop`, `restart`, `uninstall`, `status` ve `diag`. Her değer `-service` parametresiyle birlikte kullanılır. `-status`, `-diag` ve `-service status` etkileşimli teşhis konsolunu açar; bunlar yalnızca durum yazıp çıkan komutlar değildir. Bağlantı/telemetri kontrolü yapabildikleri için sadece kayıtlı merkez adresiyle çalıştırın.

```bash
sudo /opt/gnnwatchtower-agent/gnnwatchtower-agent -diag
sudo /opt/gnnwatchtower-agent/gnnwatchtower-agent -service uninstall
```

```powershell
& "$env:ProgramFiles\GNNwatchtower-Agent\gnnwatchtower-agent.exe" -diag
& "$env:ProgramFiles\GNNwatchtower-Agent\gnnwatchtower-agent.exe" -service uninstall
```

Kaldırma komutu servis kaydını kaldırır; program dizinini ve yerel anahtarları silmez. Ajan dizinindeki `agent.key` cihaza ait kimliği, `enroll.key` kayıt anahtarını, `server.url` merkez adresini, `signer.pub` ise güncelleme doğrulama açık anahtarını tutar. Bir cihazın kimlik dosyasını başka bir cihaza kopyalamayın. Servis zaten kuruluysa kurulumu tekrar çalıştırmak yerine mevcut servisi ve kayıt durumunu inceleyin.

### Komut satırı seçenekleri

| Parametre | Kullanım |
|---|---|
| `-server` | Merkez HTTPS adresi |
| `-enroll-key` | İlk kayıt anahtarı; yerelde `enroll.key` dosyasına kaydedilir |
| `-token` | Mevcut cihaz kimliği; ilk kurulumda normalde otomatik alınır |
| `-signer-key` | Güncelleme imzası için Ed25519 doğrulama açık anahtarı |
| `-interval` | Ön planda çalıştırmada rapor aralığı; varsayılan 15 saniye |
| `-require-https` | Eski kurulum komutlarıyla uyumluluk için kabul edilir; etkisi yoktur. Raporlar her zaman HTTPS ile gönderilir |
| `-version` | Sürümü gösterip çıkar |

Servis kurucusu çalışma argümanlarına `-server` ve verilmişse `-token` yazar. Kurulum komutuna `-interval` eklemek onu kalıcı servis ayarına dönüştürmez. Servisin kullandığı adresi ve ortamı ayrıca kontrol edin.

### Ajan güncelleme

**Ajan Özeti** içinden tek ajanı veya kayıtlı ajanları topluca güncelleme kuyruğuna alabilirsiniz. Talimat, ajanın sonraki raporuna verilen yanıtta iletilir. Ajan ikiliyi indirir; SHA-256 özeti ve Ed25519 imzasını doğruladıktan sonra uygular ve servisi yeniden başlatır. İşlem sırasında kısa bir raporlama aralığı oluşabilir.

Sunucunun `bin/` dizininde hedef platforma ait ikili bulunmalıdır. Sunucuyu güncellemek, bütün uzak ajanların kendiliğinden güncellendiği anlamına gelmez. `update.sh` ayrıca sunucu üzerinde mevcut `/opt/gnnwatchtower-agent` dizinini bulursa o yerel ajanı da güncelleyip yeniden başlatır.

## Sunucuyu güncelleme ve yedekleme

`update.sh` deponun `main` dalını indirip sunucu ve ajan ikililerini derler. Mevcut `.env` ve veritabanını kullanmaya devam eder:

```bash
sudo bash update.sh
sudo systemctl status gnnwatchtower.service --no-pager
```

Komutları incelenmiş deponun kök dizininden çalıştırın. Betik servisi kendisi durdurup başlatır. Tam geri dönüş kopyası istiyorsanız güncellemeden önce, servis durdurulmuşken veritabanı, varsa WAL/SHM dosyaları, yapılandırma, imza anahtarları ve eski ikilinin tutarlı bir kopyasını saklayın. Betiğin otomatik dosya kopyasını tek başına tam geri dönüş yedeği saymayın.

Panelin JSON yedeği ayarları, cihazları, servis yapılandırmalarını ve son 1000 olayı içerir; ajan metrik geçmişini içermez. Zamanlanmış yedekleme sunucu saatine göre 03:00 civarında çalışır ve 30 günlük saklama uygular. Yedekler gizli anahtarlar içerebilir; panel kullanıcılarını ve işlem kayıtlarını içermez.

İzleme kategorilerini ekleyen veritabanı geçişinden sonra eski sunucu ikilisini aynı veritabanıyla çalıştırmayın. Eski sürüm kategori sınırlarını uygulamayabilir. Geri dönüşte eşleşen eski ikili ve güncelleme öncesi veri/yapılandırma kopyası birlikte kullanılmalıdır.

## Kaynaktan derleme

Go 1.26.11 veya üzeri ile Node.js/npm gerekir. Komutlar depo kökünden ve hedef sunucu mimarisine uygun bir derleme ortamında çalıştırılır. Linux/Windows ajan örnekleri amd64 içindir:

```bash
(cd frontend && npm ci && npm run build)
mkdir -p bin
(cd backend && CGO_ENABLED=0 go build -o ../bin/gnnwatchtower ./cmd/server)
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ../bin/gnnwatchtower-agent ./cmd/agent)
(cd backend && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o ../bin/gnnwatchtower-agent.exe ./cmd/agent)
```

Arayüz derlemesi `backend/cmd/server/dist/` dizinine yazılır ve sunucu derlenirken ikiliye gömülür. Çalışma anında Node.js gerekmez. ICMP kontrolleri sunucudaki mevcut işletim sistemi `ping` komutunu kullanır; komut veya gerekli izin yoksa ölçüm bilinmiyor olarak kalır. Bunu gidermek için uygulamaya ek yetki ya da hedefte yeni servis vermeyin.

## Sorun giderme

| Belirti | Kontrol |
|---|---|
| Ajan indirme isteği 404 dönüyor | Sunucuda ilgili Linux/Windows ikilisinin `bin/` dizininde bulunup bulunmadığını kontrol edin. |
| Kurulum betiği 401 veya 403 dönüyor | Ajan Dağıtımı ekranındaki yetkili oturumu kullanın; betik uçları oturum ister. IP cihazları ajan işlemlerini kabul etmez. |
| Ajan kayıt isteği 409 dönüyor | Cihaz daha önce kaydedilmiş olabilir. Mevcut ajan kimliğini ve eşleşen envanter kaydını inceleyin; anahtar dosyalarını silerek yeniden kaydı zorlamayın. |
| Windows servisi bulunamıyor | Servis adını `GNNwatchtowerAgent` olarak kullanın ve kurulumu yönetici PowerShell ile yapın. |
| Linux servisi başlayamıyor | `journalctl -u gnnwatchtower-agent.service` çıktısını, kayıtlı merkez adresini ve TLS doğrulamasını inceleyin. |
| IP cihazında metrikler görünmüyor | Bu kategori yalnızca ICMP erişilebilirliğini izler; disk/RAID/CPU verisi toplanmaz. |
| Erişilebilirlik veya ajan verisi güncel değil | Son kontrol/örnek zamanını ve izleme profilini kontrol edin. Eski veri güncel sağlık sonucu olarak kullanılmaz. |

## Lisans

[GNU Affero General Public License v3.0](../LICENSE).
