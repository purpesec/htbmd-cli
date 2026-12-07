# Interactive terminal selector for HTB Academy.
$ErrorActionPreference = 'Stop'

if (-not (Get-Command go -CommandType Application -ErrorAction SilentlyContinue)) {
    throw 'Instala Go 1.25 o superior y agrégalo al PATH para usar este menú.'
}

function Invoke-Exporter([string[]]$arguments) {
    Push-Location -LiteralPath $PSScriptRoot
    try {
        & go run ./src @arguments
        if ($LASTEXITCODE -ne 0) { throw "El exportador terminó con código $LASTEXITCODE." }
    } finally {
        Pop-Location
    }
}

function Get-AbsolutePath([string]$path) {
    $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($path.Trim().Trim('"'))
}

function Read-Number([string]$prompt, [int]$max) {
    $text = Read-Host $prompt
    $number = 0
    if ([int]::TryParse($text, [ref]$number) -and $number -ge 0 -and $number -le $max) { return $number }
    return -1
}

$areas = @(
    @{ Label = 'Todas'; Key = '*' }
    @{ Label = 'General'; Key = 'General' }
    @{ Label = 'Ofensiva'; Key = 'Offensive' }
    @{ Label = 'Defensiva'; Key = 'Defensive' }
    @{ Label = 'Sin clasificar'; Key = '' }
)
$areaLabels = @{ General = 'General'; Offensive = 'Ofensiva'; Defensive = 'Defensiva'; '' = 'Sin clasificar' }
$languages = @(
    @{ Label = 'Según el .env'; Code = $null }
    @{ Label = 'Español'; Code = 'es' }
    @{ Label = 'Inglés (original)'; Code = '' }
    @{ Label = 'Francés'; Code = 'fr' }
    @{ Label = 'Japonés'; Code = 'ja' }
    @{ Label = 'Hindi'; Code = 'hi' }
    @{ Label = 'Árabe'; Code = 'ar' }
    @{ Label = 'Chino'; Code = 'zh' }
    @{ Label = 'Griego'; Code = 'el' }
)

$envPath = $null
foreach ($candidate in @((Join-Path $PSScriptRoot '.env'), (Join-Path $HOME '.config/htbacademy2md/.env'))) {
    if (Test-Path -LiteralPath $candidate -PathType Leaf) { $envPath = $candidate; break }
}
$documents = [Environment]::GetFolderPath('MyDocuments')
if (-not $documents) { $documents = $HOME }
$outputRoot = Join-Path $documents 'HTB-Academy'

Write-Host 'Cargando el catálogo público de HTB Academy...'
$originalEncoding = [Console]::OutputEncoding
try {
    [Console]::OutputEncoding = [Text.Encoding]::UTF8
    $json = (Invoke-Exporter @('-list', '-json', '-costs')) -join "`n"
    $items = ConvertFrom-Json -InputObject $json
} finally {
    [Console]::OutputEncoding = $originalEncoding
}

$modules = @(foreach ($area in ($areas | Select-Object -Skip 1)) {
    $items | Where-Object area -eq $area.Key
})
if ($modules.Count -eq 0) { throw 'No se encontraron módulos en el catálogo público.' }

$selectedArea = 0
$selectedLanguage = 0
$localImages = $false
$query = ''
$page = 0
$pageSize = 15

:menu while ($true) {
    $areaKey = $areas[$selectedArea].Key
    $filtered = @($modules | Where-Object {
        ($areaKey -eq '*' -or $_.area -eq $areaKey) -and
        ($_.name.IndexOf($query, [StringComparison]::OrdinalIgnoreCase) -ge 0 -or
         $_.slug.IndexOf($query, [StringComparison]::OrdinalIgnoreCase) -ge 0)
    })
    $pageCount = [Math]::Max(1, [Math]::Ceiling($filtered.Count / $pageSize))
    $page = [Math]::Min($page, $pageCount - 1)
    $shown = @($filtered | Select-Object -Skip ($page * $pageSize) -First $pageSize)

    Write-Host "`nHTB Academy | $($filtered.Count) de $($modules.Count) módulos | Página $($page + 1)/$pageCount"
    Write-Host "Área: $($areas[$selectedArea].Label) | Idioma: $($languages[$selectedLanguage].Label) | Imágenes locales: $(if ($localImages) { 'Sí' } else { 'No' })"
    if ($query) { Write-Host "Búsqueda: $query" }
    if ($shown.Count -eq 0) { Write-Host 'Sin resultados. Pulsa B para cambiar o borrar la búsqueda.' }
    for ($i = 0; $i -lt $shown.Count; $i++) {
        $module = $shown[$i]
        $price = if ($null -eq $module.costCubes) { 'Costo no disponible' }
            elseif ($module.costCubes -eq 0) { 'Gratis' }
            else { "$($module.costCubes) Cubes" }
        Write-Host ('{0,2}. [{1}] {2} [{3}]' -f ($i + 1), $areaLabels[[string]$module.area], $module.name, $price)
    }
    Write-Host "`n[B] Buscar  [A] Área  [+/-] Página  [I] Idioma  [M] Imágenes"
    Write-Host '[D] Destino  [E] Archivo .env  [Q] Salir'
    $choice = Read-Host 'Número para descargar u opción'
    if ($null -eq $choice) { break }

    try {
        switch ($choice.Trim().ToUpperInvariant()) {
            'Q' { break menu }
            'B' {
                $query = ([string](Read-Host 'Nombre del módulo (vacío para ver todos)')).Trim()
                $page = 0
                continue menu
            }
            'A' {
                for ($i = 0; $i -lt $areas.Count; $i++) { Write-Host "$i. $($areas[$i].Label)" }
                $choice = Read-Number 'Área' ($areas.Count - 1)
                if ($choice -ge 0) { $selectedArea = $choice; $page = 0 }
                continue menu
            }
            'I' {
                for ($i = 0; $i -lt $languages.Count; $i++) { Write-Host "$i. $($languages[$i].Label)" }
                $choice = Read-Number 'Idioma' ($languages.Count - 1)
                if ($choice -ge 0) { $selectedLanguage = $choice }
                continue menu
            }
            'M' { $localImages = -not $localImages; continue menu }
            '+' { $page = [Math]::Min($page + 1, $pageCount - 1); continue menu }
            '-' { $page = [Math]::Max(0, $page - 1); continue menu }
            'D' {
                Write-Host "Destino actual: $outputRoot"
                $path = Read-Host 'Nuevo destino (vacío para conservarlo)'
                if ($path) { $outputRoot = Get-AbsolutePath $path }
                continue menu
            }
            'E' {
                if ($envPath) { Write-Host "Archivo .env actual: $envPath" }
                $path = Read-Host 'Ruta de tu archivo .env (vacío para conservar el actual)'
                if ($path) {
                    $candidate = Get-AbsolutePath $path
                    if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'No se encontró el archivo indicado.' }
                    $envPath = $candidate
                }
                continue menu
            }
        }

        $number = 0
        if (-not [int]::TryParse($choice, [ref]$number) -or $number -lt 1 -or $number -gt $shown.Count) {
            Write-Host 'Opción no válida.'
            continue menu
        }
        $module = $shown[$number - 1]
        if (-not $envPath -or -not (Test-Path -LiteralPath $envPath -PathType Leaf)) {
            $path = Read-Host 'Ruta de tu archivo .env (vacío para cancelar)'
            if (-not $path) { continue menu }
            $candidate = Get-AbsolutePath $path
            if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) { throw 'No se encontró el archivo indicado.' }
            $envPath = $candidate
        }
        if ($module.slug -cnotmatch '^[a-z0-9-]+$' -or
            $module.previewURL -cne "https://academy.hackthebox.com/course/preview/$($module.slug)") {
            throw 'La página del módulo no es válida.'
        }
        $null = [IO.Directory]::CreateDirectory($outputRoot)
        $directory = Join-Path $outputRoot $module.slug
        if (Test-Path -LiteralPath $directory) {
            $suffix = [Guid]::NewGuid().ToString('N').Substring(0, 8)
            $directory = Join-Path $outputRoot "$($module.slug)-$suffix"
        }
        $null = New-Item -ItemType Directory -Path $directory
        $imageFlag = $localImages.ToString().ToLowerInvariant()
        $arguments = @('-m', $module.previewURL, '-env', $envPath, '-output', $directory, "-local_images=$imageFlag")
        $code = $languages[$selectedLanguage].Code
        if ($null -ne $code) { $arguments += "-lang=$code" }
        Write-Host "Descargando $($module.name)..."
        Invoke-Exporter $arguments
        Write-Host "Guardado en: $directory"
    } catch {
        Write-Warning $_.Exception.Message
    }
}
