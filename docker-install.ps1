$ErrorActionPreference = 'Stop'
function Invoke-Docker {
    & docker @args
    if ($LASTEXITCODE -ne 0) { throw 'Docker komutu tamamlanamadi. Yukaridaki hatayi kontrol edin.' }
}
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { throw 'Once Docker Desktop kurun ve acin: https://docs.docker.com/desktop/setup/install/windows-install/' }
$null = Invoke-Docker compose version
$null = Invoke-Docker info
if ((Invoke-Docker info --format '{{.OSType}}') -ne 'linux') { throw 'Docker Desktop Linux konteyner modunda calismali.' }
$installDir = $env:WATCHTOWER_INSTALL_DIR
if (-not $installDir) { $installDir = Join-Path $HOME 'gnnwatchtower' }
$port = if ($env:WATCHTOWER_PORT) { $env:WATCHTOWER_PORT } else { '3800' }
$bindAddress = if ($env:WATCHTOWER_BIND_ADDRESS) { $env:WATCHTOWER_BIND_ADDRESS } else { '127.0.0.1' }
$defaultTlsHosts = 'localhost,127.0.0.1'
if ($bindAddress -notin @('127.0.0.1','0.0.0.0','::','::1')) { $defaultTlsHosts += ',' + $bindAddress }
$tlsHosts = if ($env:WATCHTOWER_TLS_HOSTS) { $env:WATCHTOWER_TLS_HOSTS } else { $defaultTlsHosts }
if ($port -notmatch '^\d{1,5}$' -or [int]$port -lt 1 -or [int]$port -gt 65535) { throw 'Port 1-65535 arasinda olmali.' }
if ($bindAddress -notmatch '^[a-zA-Z0-9.:-]+$' -or $tlsHosts -notmatch '^[a-zA-Z0-9.,:-]+$') { throw 'Yayin/sertifika adresleri gecersiz.' }
if (Test-Path -LiteralPath $installDir) {
    if (-not (Test-Path -LiteralPath $installDir -PathType Container)) { throw 'Kurulum yolu klasor olmali.' }
    if ((Get-ChildItem -LiteralPath $installDir -Force | Select-Object -First 1) -and -not (Test-Path -LiteralPath (Join-Path $installDir '.watchtower-docker-install'))) { throw 'Kurulum klasoru zaten dolu. WATCHTOWER_INSTALL_DIR ile bos klasor secin; dosyalar degistirilmedi.' }
}
foreach ($container in @(Invoke-Docker ps -aq --filter volume=gnnwatchtower_data)) {
    if (-not $container) { continue }
    $project = Invoke-Docker inspect $container --format '{{index .Config.Labels "com.docker.compose.project"}}'
    if ($project -ne 'gnnwatchtower') { throw 'Baska bir Watchtower kurulumu ayni veri birimini kullaniyor. Mevcut kurulum klasorunden guncelleyin; veriler degistirilmedi.' }
}
$savedEnvironment = @{}
foreach ($name in @('WATCHTOWER_BIND_ADDRESS','WATCHTOWER_PORT','WATCHTOWER_TLS_HOSTS')) { $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
$workDir = Join-Path ([IO.Path]::GetTempPath()) ('watchtower-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $workDir | Out-Null
try {
    Write-Host '[1/4] Watchtower dosyalari indiriliyor...'
    $archive = Join-Path $workDir 'source.zip'
    Invoke-WebRequest -UseBasicParsing -Uri 'https://codeload.github.com/BigDesigner/project-gnnwatchtower/zip/refs/heads/main' -OutFile $archive
    Expand-Archive -LiteralPath $archive -DestinationPath (Join-Path $workDir 'source')
    $source = Join-Path $workDir 'source/project-gnnwatchtower-main'
    if (-not (Test-Path (Join-Path $source 'docker-compose.yml'))) { throw 'Kurulum arsivi gecersiz.' }
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
    Get-ChildItem -LiteralPath $source -Force | Copy-Item -Destination $installDir -Recurse -Force
    Set-Content -LiteralPath (Join-Path $installDir '.watchtower-docker-install') -Value 'Watchtower Docker installation' -Encoding ASCII
    $envPath = Join-Path $installDir '.env'
    if (-not (Test-Path -LiteralPath $envPath)) {
        [IO.File]::WriteAllText($envPath, "WATCHTOWER_BIND_ADDRESS=$bindAddress`nWATCHTOWER_PORT=$port`nWATCHTOWER_TLS_HOSTS=$tlsHosts`n", (New-Object Text.UTF8Encoding($false)))
    }
    Remove-Item Env:WATCHTOWER_BIND_ADDRESS, Env:WATCHTOWER_PORT, Env:WATCHTOWER_TLS_HOSTS -ErrorAction SilentlyContinue
    function Compose { Invoke-Docker compose --project-name gnnwatchtower --project-directory $installDir -f (Join-Path $installDir 'docker-compose.yml') @args }
    $null = Compose config --quiet
    Write-Host '[2/4] Imaj hazirlaniyor; ilk kurulum birkac dakika surebilir.'
    Compose build
    Write-Host '[3/4] Watchtower baslatiliyor...'
    Compose up -d --no-build
    Write-Host '[4/4] HTTPS hazirligi kontrol ediliyor...'
    $health = $null
    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        try { $health = Compose exec -T watchtower curl --noproxy '*' --cacert data/cert.pem --max-time 3 -fsS https://localhost:3800/api/health | ConvertFrom-Json; break } catch { Start-Sleep -Seconds 1 }
    }
    if (-not $health -or $health.status -ne 'healthy') { throw "Uygulama henuz hazir degil. Kurulum klasoru: $installDir" }
    $settings = Get-Content -LiteralPath $envPath -Raw | ConvertFrom-StringData
    $panelHost = $settings.WATCHTOWER_BIND_ADDRESS
    if (-not $panelHost -or $panelHost -in @('127.0.0.1', '0.0.0.0', '::')) { $panelHost = 'localhost' }
    elseif ($panelHost.Contains(':')) { $panelHost = '[' + $panelHost + ']' }
    $panelPort = $settings.WATCHTOWER_PORT
    if (-not $panelPort) { $panelPort = '3800' }
    Write-Host "`nWATCHTOWER HAZIR`nPanel: https://${panelHost}:$panelPort`nKullanici adi: admin"
    if ($health.setup_required -eq $true) { Write-Host 'Ilk parola: admin. Ilk giriste kendi parolanizi belirleyin.' }
    else { Write-Host 'Daha once belirlediginiz parolayi kullanin; mevcut parola degistirilmedi.' }
    Write-Host "Kurulum klasoru: $installDir`nAyni komutu tekrar calistirmak uygulamayi gunceller; veriler silinmez."
} finally {
    Remove-Item -LiteralPath $workDir -Recurse -Force -ErrorAction SilentlyContinue
    foreach ($name in $savedEnvironment.Keys) { [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name], 'Process') }
}
