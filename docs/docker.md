# Docker kurulumu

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

## Elle Compose kurulumu

Docker Engine ve Compose eklentisi bulunan bir Linux sunucuda, depo dizininde:

```bash
cp docker.env.example .env
docker compose up -d --build
```

Varsayılan panel: `https://localhost:3800`. İmaj `linux/amd64` içindir. ARM makinelerde amd64 emülasyonu gerekir; yerel ARM imajı bu paketlemenin kapsamında değildir. Docker Desktop üzerinde müşteri ağına erişim, Desktop sanal makinesinin mevcut rotalarına bağlıdır.

## Uzak panel ve ajan erişimi

İlk başlatmadan önce `.env` içinde yalnızca erişime zaten izin verilmiş host arayüzünü ve istemcilerin kullanacağı sertifika kimliğini belirtin. Örnek adres dokümantasyon içindir; kendi sunucu adresinizle değiştirin:

```ini
WATCHTOWER_BIND_ADDRESS=192.0.2.10
WATCHTOWER_PORT=3800
WATCHTOWER_TLS_HOSTS=192.0.2.10,watchtower.example.com
```

`WATCHTOWER_BIND_ADDRESS` portun host üzerinde hangi arayüzde yayımlanacağını belirler. `WATCHTOWER_TLS_HOSTS` ise otomatik oluşturulan sertifikaya IP/DNS adlarını ekler; port açmaz. Uygulamanın konteyner içindeki `BIND_ADDRESS=0.0.0.0` değeri host üzerindeki yayın adresinden ayrıdır. Firewall kuralı eklenmez. Docker port yayınının mevcut ağ politikanızdaki etkisini değerlendirin.

Sertifika ve imza anahtarı veri biriminde korunur. `WATCHTOWER_TLS_HOSTS` sonradan değiştirilirse mevcut sertifika otomatik yenilenmez; aksi takdirde bağlı ajanların güveni bozulabilir. Eski sertifikada host adresi yoksa anahtarları silmek yerine kontrollü sertifika geçişi hazırlayın.

## İlk giriş ve ajanlar

```bash
docker compose logs --tail=50 watchtower
```

Yeni kurulumda kullanıcı adı **admin**, parola **admin**; ilk girişte değiştirilmesi zorunludur. Mevcut veri birimleriyle başlatılan hesapların parolaları sıfırlanmaz. Önceki sürümden kalan rastgele ilk parola varsa o kurulumun mevcut giriş bilgileri geçerlidir. Özel sertifika için tarayıcı ilk bağlantıda uyarı gösterebilir. Sertifikayı güvenilir yerel konsoldan alıp parmak izini kontrol edin; sertifika doğrulamasını kapatmayın.

```bash
docker compose cp watchtower:/opt/gnnwatchtower/data/cert.pem ./watchtower-public-cert.pem
openssl x509 -in ./watchtower-public-cert.pem -noout -fingerprint -sha256
```

İmaj gömülü arayüz, sunucu, Linux amd64 ajanı ve Windows amd64 ajanını içerir. Windows sürüm kaynağı da derlenir. **Ajan Özeti > Ajan Dağıtımı** ekranındaki komutlar kullanılabilir; host IP/DNS adresi sertifikada bulunmalıdır. Ajanların bağlantı kurduğu adresi `localhost` olarak dağıtmayın.

## Güncelleme

```bash
git pull --ff-only
docker compose build --pull
docker compose stop watchtower
# Aşağıdaki yedekleme adımını burada uygulayın.
docker compose up -d --no-build
```

`update.sh` systemd kurulumu içindir; konteyner içinde çalıştırılmaz. Derleme mevcut konteyner çalışırken yapılabilir. Sunucu, sertifikalar ve kayıt anahtarları volume üzerinden korunur; ajan ikilileri yeni imajdan gelir. Çalışan konteynerin ikilisini elle değiştirmeyin.

## Tutarlı yedek

Servisi durdurduktan sonra tüm veri dizinini, önceki imaj kimliğini ve kullanılan Compose/ortam ayarlarını güvenli bir yerde saklayın:

```bash
mkdir -p ./private-backup
docker compose stop watchtower
docker compose cp watchtower:/opt/gnnwatchtower/data ./private-backup/data
docker compose cp watchtower:/opt/gnnwatchtower/backups ./private-backup/backups
docker compose images -q watchtower > ./private-backup/image-id.txt
docker compose start watchtower
```

Yedek müşteri verisi, ajan anahtarları ve özel imza/TLS anahtarlarını içerir; repoya koymayın. `docker compose down -v` veri birimlerini siler; güncelleme için kullanmayın. Geri dönüş için önceki imajla birlikte ona uygun durdurulmuş veri yedeğini kullanın. systemd kurulumu Docker'a kendiliğinden taşınmaz; iki uygulamayı aynı SQLite dosyası üzerinde birlikte çalıştırmayın.

## Yetkiler ve kalıcılık

Servis UID/GID `10001:10001` ile, root olmadan ve tüm Linux capability'leri düşürülmüş olarak çalışır. Host ağı, Docker soketi ve privileged mod kullanılmaz. Dosya sistemi salt okunurdur; yalnızca data/backups/logs birimleri ve sınırlı `/tmp` yazılabilirdir. Yeni volume'ler imajdaki sahiplikten oluşturulur; eski root sahipliğindeki birimlerin izinleri operatör tarafından düzeltilmelidir. Sorunu root konteynerle çalıştırarak çözmeyin.

ICMP yalnızca konteynerin mevcut ping grup izniyle çalışır. Ağ cihazı/firewall ping'i filtreliyorsa izleme görünürlüğü sınırlıdır; yeni servis veya capability açılmaz. Varsayılan port paylaşımı loopback ile sınırlıdır.

## Tek komut kurulum seçenekleri

Kurulum klasörü `WATCHTOWER_INSTALL_DIR` ile, port `WATCHTOWER_PORT` ile seçilebilir. İlk kurulumda uzak erişim zaten yetkilendirilmişse `WATCHTOWER_BIND_ADDRESS` ve `WATCHTOWER_TLS_HOSTS` açıkça belirtilebilir; varsayılan loopback erişimi kendiliğinden genişletilmez. Örneğin Bash: `curl -fsSL https://raw.githubusercontent.com/BigDesigner/project-gnnwatchtower/main/docker-install.sh | WATCHTOWER_BIND_ADDRESS=192.0.2.10 WATCHTOWER_TLS_HOSTS=192.0.2.10 bash`. Mevcut `.env` her zaman korunur; seçenekler yalnızca yeni ortam dosyası oluşturulurken uygulanır.

Betikler `gnnwatchtower` Compose proje adını kullanır. Başka bir Compose projesinin aynı veri birimini kullanması veya hedef klasörün ilgisiz dosyalar içermesi durumunda kurulum durur; mevcut kurulumun üzerine habersiz yazılmaz. İlk sürüm `linux/amd64` paketler; ARM/Raspberry Pi için uygun amd64 emülasyonu ayrıca gereklidir ve betik bunu ayrıcalıklı yardımcılarla kurmaz. Windows PowerShell betiği, yürütme politikasını değiştirmeden okunabilir betiği indirip çalıştırır.
