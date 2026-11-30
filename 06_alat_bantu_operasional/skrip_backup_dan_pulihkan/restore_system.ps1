# System Restore Script for OSI AI Incident Analysis System
# Restores databases, Docker volumes, configs, and Atomic source folders with rollback.

param (
    [Parameter(Mandatory=$true)]
    [string]$BackupFile,

    [Parameter(Mandatory=$false)]
    [string]$Password,

    [Parameter(Mandatory=$false)]
    [switch]$DryRun
)

. (Join-Path $PSScriptRoot "restore_helpers.ps1")

$ProjectRoot = Split-Path -Parent (Split-Path -Parent -Path $PSScriptRoot)
$backupsDir = Join-Path $ProjectRoot "backups"
$7z = "C:\Program Files\7-Zip\7z.exe"

Write-Host "====================================================" -ForegroundColor Green
if ($DryRun) {
    Write-Host "      OSI SYSTEM RESTORE UTILITY (DRY RUN MODE)" -ForegroundColor Yellow
} else {
    Write-Host "      OSI SYSTEM RESTORE UTILITY" -ForegroundColor Green
}
Write-Host "====================================================" -ForegroundColor Green

$EnvFile = Join-Path $ProjectRoot ".env"
$EnvVars = @{}
if (Test-Path $EnvFile) {
    Get-Content $EnvFile | Where-Object { $_ -match '=' -and $_ -notmatch '^#' } | ForEach-Object {
        $parts = $_ -split '=', 2
        $EnvVars[$parts[0].Trim()] = $parts[1].Trim().Trim('"').Trim("'")
    }
}

if (-not $Password) {
    if ($EnvVars.ContainsKey("BACKUP_PASSWORD")) {
        $Password = $EnvVars["BACKUP_PASSWORD"]
    } elseif ($EnvVars.ContainsKey("OSI_SECURITY_KEY")) {
        $Password = $EnvVars["OSI_SECURITY_KEY"]
    } elseif ([Environment]::UserInteractive) {
        $SecPassword = Read-Host -Prompt "Enter backup decryption password" -AsSecureString
        $BSTR = [System.Runtime.InteropServices.Marshal]::SecureStringToBSTR($SecPassword)
        $Password = [System.Runtime.InteropServices.Marshal]::PtrToStringAuto($BSTR)
    } else {
        Write-Error "Backup password is required to decrypt the archive."
        exit 1
    }
}

$ResolvedBackupPath = $BackupFile
if (-not (Test-Path $ResolvedBackupPath)) {
    $found = Get-ChildItem -Path $backupsDir -Filter $BackupFile -Recurse -File -ErrorAction SilentlyContinue
    if ($found) { $ResolvedBackupPath = $found.FullName } else {
        Write-Error "Backup archive file not found: $BackupFile"
        exit 1
    }
}
Write-Host "[RESTORE] Using backup archive: $ResolvedBackupPath" -ForegroundColor Cyan

$hashFile = "$ResolvedBackupPath.sha256"
if (Test-Path $hashFile) {
    $expectedHash = (Get-Content $hashFile).Trim()
    $computedHash = (Get-FileHash -Path $ResolvedBackupPath -Algorithm SHA256).Hash
    if ($expectedHash -ne $computedHash) {
        Write-Error "Checksum mismatch! Expected=$expectedHash Computed=$computedHash"
        exit 1
    }
    Write-Host "[RESTORE] Checksum valid: $computedHash" -ForegroundColor Green
} else {
    Write-Host "[WARN] .sha256 file not found. Skipping checksum verification." -ForegroundColor Yellow
}

$TempRestoreFolder = Join-Path $backupsDir "temp_restore"
if (Test-Path $TempRestoreFolder) { Remove-Item -Path $TempRestoreFolder -Recurse -Force | Out-Null }
New-Item -ItemType Directory -Path $TempRestoreFolder | Out-Null
$TempBackupFolderWSL = "/mnt/d/" + $TempRestoreFolder.Substring(3).Replace("\", "/")

if (-not (Test-Path $7z)) {
    Write-Error "7-Zip not found at $7z."
    Remove-Item -Path $TempRestoreFolder -Recurse -Force
    exit 1
}

& $7z @("e", $ResolvedBackupPath, "-o$TempRestoreFolder", "-p$Password", "backup_manifest.json", "models_manifest.json", "docker_inventory.txt", "-y") | Out-Null
if ($LASTEXITCODE -ne 0) {
    Write-Error "Decryption or extraction failed."
    Remove-Item -Path $TempRestoreFolder -Recurse -Force
    exit 1
}

$manifestFile = Join-Path $TempRestoreFolder "backup_manifest.json"
if (-not (Test-Path $manifestFile)) {
    Write-Error "Archive validation failed: backup_manifest.json missing."
    Remove-Item -Path $TempRestoreFolder -Recurse -Force
    exit 1
}
$manifest = Get-Content $manifestFile | ConvertFrom-Json
Write-Host "[MANIFEST] Version=$($manifest.version) Created=$($manifest.created) Host=$($manifest.hostname)" -ForegroundColor Cyan

$wslCheck = wsl -l -v 2>&1
if ($LASTEXITCODE -ne 0) { Write-Error "WSL unavailable."; Remove-Item -Path $TempRestoreFolder -Recurse -Force; exit 1 }
$dockerCheck = wsl -d Ubuntu -e sh -c "docker ps" 2>&1
if ($LASTEXITCODE -ne 0) { Write-Error "Docker offline inside WSL Ubuntu."; Remove-Item -Path $TempRestoreFolder -Recurse -Force; exit 1 }

if ($DryRun) {
    Write-Host "[DRY RUN SUCCESS] Pre-flight checks passed." -ForegroundColor Yellow
    Remove-Item -Path $TempRestoreFolder -Recurse -Force
    exit 0
}

Write-Host "[RESTORE] Creating live rollback snapshot..." -ForegroundColor Yellow
$RollbackDir = Join-Path $backupsDir "temp_rollback"
if (Test-Path $RollbackDir) { Remove-Item -Path $RollbackDir -Recurse -Force }
New-Item -ItemType Directory -Path $RollbackDir | Out-Null
$RollbackDirWSL = "/mnt/d/" + $RollbackDir.Substring(3).Replace("\", "/")

$dbName = if ($EnvVars["DB_NAME"]) { $EnvVars["DB_NAME"] } else { "osi_system" }
if ((wsl -d Ubuntu -e sh -c "docker ps --filter 'name=osi-postgres' --format '{{.Names}}'" 2>&1) -match "osi-postgres") {
    New-Item -ItemType Directory -Path "$RollbackDir\postgres" -Force | Out-Null
    wsl -d Ubuntu -e sh -c "docker exec -i osi-postgres pg_dump -U postgres -Fc --clean --if-exists --create $dbName > '$RollbackDirWSL/postgres/database.dump'" 2>&1 | Out-Null
}
if ((wsl -d Ubuntu -e sh -c "docker ps --filter 'name=osi-redis' --format '{{.Names}}'" 2>&1) -match "osi-redis") {
    New-Item -ItemType Directory -Path "$RollbackDir\redis" -Force | Out-Null
    wsl -d Ubuntu -e sh -c "docker exec -i osi-redis redis-cli SAVE && docker cp osi-redis:/data/dump.rdb '$RollbackDirWSL/redis/dump.rdb'" 2>&1 | Out-Null
}

New-Item -ItemType Directory -Path "$RollbackDir\volumes" -Force | Out-Null
$volumesOutput = wsl -d Ubuntu -e sh -c "docker volume ls --format '{{.Name}}'" 2>&1
foreach ($vol in ($volumesOutput -split "`n" | Where-Object { $_.Trim() -ne "" })) {
    $v = $vol.Trim()
    if ($v -match "postgres_data|redis_data|n8n_data_vol|osi") {
        wsl -d Ubuntu -e sh -c "docker run --rm -v ${v}:/data -v '${RollbackDirWSL}/volumes:/backup' busybox tar czf /backup/${v}.tar.gz -C /data ." 2>&1 | Out-Null
    }
}

Write-Host "[RESTORE] Extracting full backup archive..." -ForegroundColor Yellow
& $7z @("x", $ResolvedBackupPath, "-o$TempRestoreFolder", "-p$Password", "-y") | Out-Null

try {
    $VolTarballs = Get-ChildItem -Path "$TempRestoreFolder\docker\volumes" -Filter "*.tar.gz" -ErrorAction SilentlyContinue
    foreach ($tar in $VolTarballs) {
        $volName = $tar.BaseName
        $actualVolName = if ($volName -eq "postgres_data") { "incident-analysis_postgres_data" }
                         elseif ($volName -eq "redis_data") { "incident-analysis_redis_data" }
                         else { $volName }
        wsl -d Ubuntu -e sh -c "docker run --rm -v ${actualVolName}:/data -v '${TempBackupFolderWSL}/docker/volumes:/backup' busybox sh -c 'rm -rf /data/* && tar xzf /backup/${volName}.tar.gz -C /data'" 2>&1 | Out-Null
    }

    if (Test-Path (Join-Path $TempRestoreFolder "postgres\database.dump")) {
        wsl -d Ubuntu -e sh -c "docker exec -i osi-postgres pg_restore -U postgres -d postgres --clean --create < '$TempBackupFolderWSL/postgres/database.dump'" 2>&1 | Out-Null
    }
    if (Test-Path (Join-Path $TempRestoreFolder "redis\dump.rdb")) {
        wsl -d Ubuntu -e sh -c "docker cp '$TempBackupFolderWSL/redis/dump.rdb' osi-redis:/data/dump.rdb && docker restart osi-redis" 2>&1 | Out-Null
    }

    Restore-AtomicConfigsAndCode -TempRestoreFolder $TempRestoreFolder -ProjectRoot $ProjectRoot

    $wslCompose = "/mnt/d/AI-AGEN DRIVEN INTELLIGENT INCIDENT ANALIS/05_infrastruktur_dan_database/pengaturan_kontainer_docker"
    wsl -d Ubuntu -e sh -c "cd '$wslCompose' && docker compose restart" 2>&1 | Out-Null
    Start-Sleep -Seconds 10

    Invoke-PostRestoreVerification

    Remove-Item -Path $TempRestoreFolder -Recurse -Force
    Remove-Item -Path $RollbackDir -Recurse -Force
    Write-Host "[SUCCESS] RESTORE COMPLETED AND SYSTEM IS LIVE!" -ForegroundColor Green
} catch {
    Write-Host "   Error: $_" -ForegroundColor Red
    Invoke-RestoreRollback -RollbackDir $RollbackDir -RollbackDirWSL $RollbackDirWSL
    Remove-Item -Path $TempRestoreFolder -Recurse -Force -ErrorAction SilentlyContinue
    exit 1
}
