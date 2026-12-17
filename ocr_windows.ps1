$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime

$ocrType = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType=WindowsRuntime]
$decoderType = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Foundation, ContentType=WindowsRuntime]
$bitmapType = [Windows.Graphics.Imaging.SoftwareBitmap, Windows.Foundation, ContentType=WindowsRuntime]
$resultType = [Windows.Media.Ocr.OcrResult, Windows.Foundation, ContentType=WindowsRuntime]
$languageType = [Windows.Globalization.Language, Windows.Foundation, ContentType=WindowsRuntime]
$asTask = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.IsGenericMethodDefinition -and
    $_.GetGenericArguments().Length -eq 1 -and $_.GetParameters().Length -eq 1 -and
    $_.GetParameters()[0].ParameterType.Name -eq ('IAsyncOperation' + [char]96 + '1')
} | Select-Object -First 1

function Wait-Operation($operation, [Type]$type) {
    $task = $asTask.MakeGenericMethod($type).Invoke($null, @($operation))
    $task.GetAwaiter().GetResult()
}

$language = $env:ISLAND_OCR_LANGUAGE
if ($language) {
    $engine = $ocrType::TryCreateFromLanguage($languageType::new($language))
} else {
    $engine = $ocrType::TryCreateFromUserProfileLanguages()
}
if ($null -eq $engine) {
    [Console]::Error.WriteLine('ISLAND_OCR_NO_LANGUAGE')
    exit 3
}

$source = [IO.MemoryStream]::new()
$stream = [Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Foundation, ContentType=WindowsRuntime]::new()
$writer = [Windows.Storage.Streams.DataWriter, Windows.Foundation, ContentType=WindowsRuntime]::new($stream)
try {
    [Console]::OpenStandardInput().CopyTo($source)
    $writer.WriteBytes($source.ToArray())
    $null = Wait-Operation ($writer.StoreAsync()) ([uint32])
    $null = $writer.DetachStream()
    $stream.Seek(0)
    $decoder = Wait-Operation ($decoderType::CreateAsync($stream)) $decoderType
    $transform = [Windows.Graphics.Imaging.BitmapTransform, Windows.Foundation, ContentType=WindowsRuntime]::new()
    $side = [Math]::Max($decoder.PixelWidth, $decoder.PixelHeight)
    $limit = $ocrType::MaxImageDimension
    if ($side -gt $limit) {
        $transform.ScaledWidth = [uint32][Math]::Max(1, [Math]::Floor($decoder.PixelWidth * $limit / $side))
        $transform.ScaledHeight = [uint32][Math]::Max(1, [Math]::Floor($decoder.PixelHeight * $limit / $side))
    }
    $bitmap = Wait-Operation ($decoder.GetSoftwareBitmapAsync(
        [Windows.Graphics.Imaging.BitmapPixelFormat, Windows.Foundation, ContentType=WindowsRuntime]::Bgra8,
        [Windows.Graphics.Imaging.BitmapAlphaMode, Windows.Foundation, ContentType=WindowsRuntime]::Ignore,
        $transform,
        [Windows.Graphics.Imaging.ExifOrientationMode, Windows.Foundation, ContentType=WindowsRuntime]::IgnoreExifOrientation,
        [Windows.Graphics.Imaging.ColorManagementMode, Windows.Foundation, ContentType=WindowsRuntime]::DoNotColorManage
    )) $bitmapType
    try {
        $result = Wait-Operation ($engine.RecognizeAsync($bitmap)) $resultType
        $words = @(foreach ($line in $result.Lines) {
            foreach ($word in $line.Words) {
                $box = $word.BoundingRect
                @{ text = $word.Text; x = $box.X; y = $box.Y; width = $box.Width; height = $box.Height }
            }
        })
        $layout = @{
            text = ($result.Lines | ForEach-Object { $_.Text }) -join [Environment]::NewLine
            words = $words
        }
        [Console]::Write(($layout | ConvertTo-Json -Compress -Depth 4))
    } finally {
        $bitmap.Dispose()
    }
} finally {
    $writer.Dispose()
    $stream.Dispose()
    $source.Dispose()
}
