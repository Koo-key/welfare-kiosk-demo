# 주민센터 AI 복지안내 키오스크 - 이 컴퓨터 안 음성 인식 모델 받기
# install.ps1 이 부르고, 실패했을 때는 C:\welfare-kiosk\음성인식 설치.bat 으로 다시 실행할 수 있어요.
# 모델 파일(수백 MB)을 인터넷에서 한 번만 받아 C:\welfare-kiosk\stt 에 둡니다. 받은 뒤에는 인터넷 없이 돌아요.
param([string]$Src = '')
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$dir = Split-Path -Parent $MyInvocation.MyCommand.Path
$stt = Join-Path $dir 'stt'
function Say($t, $c = 'White') { Write-Host $t -ForegroundColor $c }

# 알려진 모델: 이름 = 크기(바이트), SHA256 (huggingface.co/ggerganov/whisper.cpp)
$known = @{
  'ggml-small-q8_0.bin' = @(264464607, '49c8fb02b65e6049d5fa6c04f81f53b867b5ec9540406812c643f177317f779f');
  'ggml-base-q8_0.bin'  = @(81768585,  'c577b9a86e7e048a0b7eada054f4dd79a56bbfa911fbdacf900ac5b567cbb7d9')
}

# settings.ini 의 stt_model (없으면 기본)
$name = 'ggml-small-q8_0.bin'
$ini = Join-Path $dir 'settings.ini'
if (Test-Path $ini) {
  $line = Get-Content $ini -Encoding UTF8 | Where-Object { $_ -match '^\s*stt_model\s*=\s*\S' } | Select-Object -First 1
  if ($line -match '=\s*(\S+)\s*$') { $name = $Matches[1] }
}
New-Item -ItemType Directory -Force -Path $stt | Out-Null
$dest = Join-Path $stt $name

function Good($f) {
  if (-not (Test-Path $f)) { return $false }
  if (-not $known.ContainsKey($name)) { return ((Get-Item $f).Length -gt 10MB) }
  $k = $known[$name]
  if ((Get-Item $f).Length -ne $k[0]) { return $false }
  return ((Get-FileHash $f -Algorithm SHA256).Hash.ToLower() -eq $k[1])
}

Say ''
Say "=== 음성 인식 모델 준비: $name ===" 'Cyan'
if (Good $dest) { Say '이미 받아 두었어요. 그대로 씁니다.' 'Green'; exit 0 }

# 1) 설치 폴더(압축 푼 곳)의 stt 폴더나 같은 폴더에 모델이 있으면 복사 (인터넷이 막힌 곳용)
foreach ($c in @((Join-Path $Src "stt\$name"), (Join-Path $Src $name))) {
  if ($Src -and (Test-Path $c) -and (Good $c)) {
    Copy-Item $c $dest -Force; Say '설치 폴더에 있던 모델 파일을 복사했어요.' 'Green'; exit 0
  }
}

# 2) 인터넷에서 받기
$url = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/$name"
$tmp = "$dest.part"
Say '인터넷에서 받는 중이에요. 크기가 커서 몇 분 걸릴 수 있어요. 창을 닫지 마세요.' 'Yellow'
try {
  $curl = Join-Path $env:WINDIR 'System32\curl.exe'
  if (Test-Path $curl) {
    & $curl -L --fail --retry 3 --retry-delay 5 -o $tmp $url
    if ($LASTEXITCODE -ne 0) { throw "내려받기 실패 (curl $LASTEXITCODE)" }
  } else {
    Invoke-WebRequest -Uri $url -OutFile $tmp -UseBasicParsing
  }
  if (-not (Good $tmp)) { Remove-Item $tmp -ErrorAction SilentlyContinue; throw '받은 파일이 원래 파일과 달라요 (중간에 끊겼거나 바뀐 파일)' }
  Move-Item $tmp $dest -Force
  Say '음성 인식 모델을 받았어요. 이제 목소리는 이 컴퓨터 안에서만 글자로 바뀌어요.' 'Green'
  exit 0
} catch {
  Remove-Item $tmp -ErrorAction SilentlyContinue
  Say ('음성 인식 모델을 받지 못했어요: ' + $_.Exception.Message) 'Red'
  Say '기관 인터넷이 막았을 수 있어요. 다른 컴퓨터에서 아래 주소의 파일을 받아' 'Yellow'
  Say "  $url" 'Yellow'
  Say "C:\welfare-kiosk\stt 폴더에 넣으면 돼요. (그동안 마이크 버튼은 숨겨지고 버튼·글자로 안내해요)" 'Yellow'
  exit 1
}
