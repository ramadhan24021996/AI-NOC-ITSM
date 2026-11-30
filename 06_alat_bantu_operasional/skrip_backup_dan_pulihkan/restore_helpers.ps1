# Helper functions for restore_system.ps1 (verification, source restore, rollback)

function Test-Port {
    param([string]$IP, [int]$Port)
    $tcp = New-Object System.Net.Sockets.TcpClient
    $connect = $tcp.BeginConnect($IP, $Port, $null, $null)
    $success = $connect.AsyncWaitHandle.WaitOne(2000, $false)
    $conn = $tcp.Connected
    $tcp.Close()
    return ($success -and $conn)
}

function Restore-AtomicConfigsAndCode {
    param([string]$TempRestoreFolder, [string]$ProjectRoot)

    Write-Host "[RESTORE] Restoring configuration files..." -ForegroundColor Yellow
    $cfgDir = Join-Path $ProjectRoot "05_infrastruktur_dan_database\config_ai_dan_portal"
    $dockerDir = Join-Path $ProjectRoot "05_infrastruktur_dan_database\pengaturan_kontainer_docker"
    if (Test-Path "$TempRestoreFolder\config\.env") {
        Copy-Item "$TempRestoreFolder\config\.env" "$ProjectRoot\.env" -Force
    }
    if (Test-Path "$TempRestoreFolder\config\ai_config.json") {
        Copy-Item "$TempRestoreFolder\config\ai_config.json" "$cfgDir\ai_config.json" -Force
    }
    if (Test-Path "$TempRestoreFolder\config\remote_settings.json") {
        Copy-Item "$TempRestoreFolder\config\remote_settings.json" "$cfgDir\remote_settings.json" -Force
    }

    Write-Host "[RESTORE] Restoring Atomic infrastructure & source mappings..." -ForegroundColor Yellow
    if (Test-Path "$TempRestoreFolder\docker\docker-compose.yml") {
        Copy-Item "$TempRestoreFolder\docker\docker-compose.yml" "$dockerDir\docker-compose.yml" -Force
    }
    if (Test-Path "$TempRestoreFolder\docker\Dockerfile") {
        Copy-Item "$TempRestoreFolder\docker\Dockerfile" (Join-Path $ProjectRoot "02_program_siap_jalan_apps\server_portal_web\Dockerfile") -Force
    }
    $mapDirs = @{
        "backend"  = "04_otak_ai_python"
        "frontend" = "01_tampilan_web"
        "scripts"  = "06_alat_bantu_operasional"
    }
    foreach ($k in $mapDirs.Keys) {
        $src = Join-Path "$TempRestoreFolder\source" $k
        if (Test-Path $src) {
            $dst = Join-Path $ProjectRoot $mapDirs[$k]
            if (-not (Test-Path $dst)) { New-Item -ItemType Directory -Path $dst -Force | Out-Null }
            Copy-Item -Path "$src\*" -Destination $dst -Recurse -Force
        }
    }
    foreach ($sf in (Get-ChildItem -Path "$TempRestoreFolder\source" -File -ErrorAction SilentlyContinue)) {
        Copy-Item -Path $sf.FullName -Destination $ProjectRoot -Force
    }
}

function Invoke-PostRestoreVerification {
    $pgHealthy = wsl -d Ubuntu -e sh -c "docker inspect --format='{{.State.Health.Status}}' osi-postgres" 2>&1
    $redisHealthy = wsl -d Ubuntu -e sh -c "docker inspect --format='{{.State.Health.Status}}' osi-redis" 2>&1

    $nginxHTTP = Test-Port "127.0.0.1" 8099
    $nginxHTTPS = Test-Port "127.0.0.1" 9443
    $goIngestion = Test-Port "127.0.0.1" 18800
    $secureRelay = Test-Port "127.0.0.1" 9998
    $launcherService = Test-Port "127.0.0.1" 44600

    Write-Host "=== HEALTH CHECKS ===" -ForegroundColor Cyan
    Write-Host "  PostgreSQL Container Health : $(if ($pgHealthy -match 'healthy'){'HEALTHY'}else{'UNHEALTHY'})"
    Write-Host "  Redis Container Health      : $(if ($redisHealthy -match 'healthy'){'HEALTHY'}else{'UNHEALTHY'})"
    Write-Host "  Nginx HTTP Portal (8099)    : $(if ($nginxHTTP){'LIVE'}else{'DEAD'})"
    Write-Host "  Nginx HTTPS Portal (9443)   : $(if ($nginxHTTPS){'LIVE'}else{'DEAD'})"
    Write-Host "  Go Ingestion Server (18800) : $(if ($goIngestion){'LIVE'}else{'DEAD'})"
    Write-Host "  Secure Relay (9998)         : $(if ($secureRelay){'LIVE'}else{'DEAD'})"
    Write-Host "  Remote Launcher (44600)     : $(if ($launcherService){'LIVE'}else{'DEAD'})"

    if (-not ($nginxHTTP -and $nginxHTTPS -and $goIngestion -and $secureRelay -and ($pgHealthy -match "healthy") -and ($redisHealthy -match "healthy"))) {
        throw "One or more core services failed verification after restore."
    }
}

function Invoke-RestoreRollback {
    param([string]$RollbackDir, [string]$RollbackDirWSL)
    Write-Host "====================================================" -ForegroundColor Red
    Write-Host "   CRITICAL ERROR DETECTED! INITIATING ROLLBACK..." -ForegroundColor Red
    Write-Host "====================================================" -ForegroundColor Red
    try {
        $rollbackTarballs = Get-ChildItem -Path "$RollbackDir\volumes" -Filter "*.tar.gz" -ErrorAction SilentlyContinue
        foreach ($tar in $rollbackTarballs) {
            $volName = $tar.BaseName
            wsl -d Ubuntu -e sh -c "docker run --rm -v ${volName}:/data -v '${RollbackDirWSL}/volumes:/backup' busybox sh -c 'rm -rf /data/* && tar xzf /backup/${volName}.tar.gz -C /data'" 2>&1 | Out-Null
        }
        $rollbackDB = Join-Path $RollbackDir "postgres\database.dump"
        if (Test-Path $rollbackDB) {
            wsl -d Ubuntu -e sh -c "docker exec -i osi-postgres pg_restore -U postgres -d postgres --clean --create < '$RollbackDirWSL/postgres/database.dump'" 2>&1 | Out-Null
        }
        $rollbackRedis = Join-Path $RollbackDir "redis\dump.rdb"
        if (Test-Path $rollbackRedis) {
            wsl -d Ubuntu -e sh -c "docker cp '$RollbackDirWSL/redis/dump.rdb' osi-redis:/data/dump.rdb && docker restart osi-redis" 2>&1 | Out-Null
        }
        $wslCompose = "/mnt/d/AI-AGEN DRIVEN INTELLIGENT INCIDENT ANALIS/05_infrastruktur_dan_database/pengaturan_kontainer_docker"
        wsl -d Ubuntu -e sh -c "cd '$wslCompose' && docker compose restart" 2>&1 | Out-Null
        Write-Host "[ROLLBACK] System reverted to pre-restore state." -ForegroundColor Green
    } catch {
        Write-Error "CRITICAL: Rollback failed! Error: $_"
    }
}
