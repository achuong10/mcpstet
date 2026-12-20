<#
.SYNOPSIS
Save an MCP server's tool list and instructions for MCPstet.

.DESCRIPTION
Saves the server's initialize and tools/list responses exactly as the server
sent them. The file is written only when the server answered both requests.
This script starts or contacts the server; MCPstet itself never does. See
docs/EXPORT.md. Works in Windows PowerShell 5.1 and PowerShell 7.

.EXAMPLE
.\export.ps1 -Out tickets.json -Command 'npx -y @example/tickets-mcp'
A server that runs as a local command. Give the whole command line as one
string, quoted the way Windows quotes arguments: "C:\My Servers\server.exe" --flag

.EXAMPLE
.\export.ps1 -Out tickets.json -Url https://mcp.example.com/mcp -Header "Authorization: Bearer $env:TOKEN"
A server at an HTTP address.
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    # Where to save the export.
    [string]$Out = 'export.json',
    # A server at an HTTP address.
    [string]$Url,
    # HTTP headers, such as "Authorization: Bearer $env:TOKEN".
    [string[]]$Header = @(),
    # How long to wait for the server, in seconds.
    [int]$Timeout = 30,
    # A server that runs as a local command: the whole command line.
    [string]$Command
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2

$version = '2025-11-25'
$initialize = '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"' + $version + '","capabilities":{},"clientInfo":{"name":"mcpstet-export","version":"1"}}}'
$initialized = '{"jsonrpc":"2.0","method":"notifications/initialized"}'
$list = '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'

# Latin-1 maps every byte to one character and back, so the server's bytes are
# saved unchanged whatever their encoding.
$bytes = [Text.Encoding]::GetEncoding(28591)

function Stop-Export([string]$Message) {
    [Console]::Error.WriteLine("export.ps1: $Message")
    exit 1
}

function Test-Answer([string]$Text, [int]$Id) {
    return $Text -match ('^\s*\{.*"id"\s*:\s*' + $Id + '\s*[,}]')
}

function Save-FromCommand([string]$CommandLine) {
    # Windows passes a command line as one string. Only the program is split
    # off, to find it; the arguments pass on unchanged.
    $CommandLine = $CommandLine.Trim()
    if ($CommandLine -match '^"([^"]+)"(.*)$' -or $CommandLine -match '^(\S+)(.*)$') {
        $program, $arguments = $Matches[1], $Matches[2].Trim()
    } else {
        Stop-Export 'the command is empty'
    }
    $found = Get-Command -Name $program -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $found) { Stop-Export "cannot find the program $program" }
    $info = New-Object Diagnostics.ProcessStartInfo
    if ($found.Path -match '\.(cmd|bat)$') {
        # Batch files, such as npx.cmd, run through cmd.exe.
        $info.FileName = $env:ComSpec
        $info.Arguments = '/d /s /c ""' + $found.Path + '" ' + $arguments + '"'
    } else {
        $info.FileName = $found.Path
        $info.Arguments = $arguments
    }
    $info.UseShellExecute = $false
    $info.RedirectStandardInput = $true
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $info.StandardOutputEncoding = $bytes
    $info.StandardErrorEncoding = [Text.Encoding]::UTF8

    $process = [Diagnostics.Process]::Start($info)
    $errors = $process.StandardError.ReadToEndAsync()
    $process.StandardInput.NewLine = "`n"
    $process.StandardInput.AutoFlush = $true
    # Many servers stop as soon as their input ends, so it stays open until
    # both answers are in.
    $process.StandardInput.WriteLine($initialize)
    $process.StandardInput.WriteLine($initialized)
    $process.StandardInput.WriteLine($list)

    $answers = @{}
    $deadline = [DateTime]::UtcNow.AddSeconds($Timeout)
    $read = $process.StandardOutput.ReadLineAsync()
    $ended = $false
    while ($answers.Count -lt 2 -and [DateTime]::UtcNow -lt $deadline) {
        if (-not $read.Wait(200)) { continue }
        $output = $read.Result
        if ($null -eq $output) { $ended = $true; break }
        foreach ($id in 1, 2) {
            if (-not $answers.ContainsKey($id) -and (Test-Answer $output $id)) { $answers[$id] = $output }
        }
        $read = $process.StandardOutput.ReadLineAsync()
    }

    try { $process.StandardInput.Close() } catch { }
    if (-not $process.WaitForExit(2000)) {
        # Stop the whole tree: cmd.exe would leave its child running.
        & taskkill.exe /T /F /PID $process.Id 2>&1 | Out-Null
        $process.WaitForExit(2000) | Out-Null
    }

    if ($answers.Count -lt 2) {
        if ($ended) {
            $message = 'the server stopped before it answered both requests'
            $log = ''
            if ($errors.Wait(1000)) { $log = $errors.Result.Trim() }
            if ($log) {
                $tail = ($log -split "`r?`n" | Select-Object -Last 20) -join [Environment]::NewLine
                $message += [Environment]::NewLine + 'Its last messages:' + [Environment]::NewLine + $tail
            }
            Stop-Export $message
        }
        $missing = @()
        if (-not $answers.ContainsKey(1)) { $missing += 'initialize' }
        if (-not $answers.ContainsKey(2)) { $missing += 'tools/list' }
        Stop-Export "no answer to $($missing -join ' and ') after $Timeout seconds; raise -Timeout if the server needs longer to start"
    }
    return , $bytes.GetBytes($answers[1] + "`n" + $answers[2] + "`n")
}

function Save-FromUrl {
    Add-Type -AssemblyName System.Net.Http
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $client = New-Object Net.Http.HttpClient
    $client.Timeout = [TimeSpan]::FromSeconds($Timeout)
    $session = $null
    $saved = New-Object IO.MemoryStream
    foreach ($step in @(@('initialize', $initialize, $true), @('notifications/initialized', $initialized, $false), @('tools/list', $list, $true))) {
        $name, $body, $keep = $step
        $request = New-Object Net.Http.HttpRequestMessage([Net.Http.HttpMethod]::Post, $Url)
        $request.Content = New-Object Net.Http.StringContent($body, [Text.Encoding]::UTF8, 'application/json')
        $request.Headers.TryAddWithoutValidation('Accept', 'application/json, text/event-stream') | Out-Null
        $request.Headers.TryAddWithoutValidation('MCP-Protocol-Version', $version) | Out-Null
        if ($session) { $request.Headers.TryAddWithoutValidation('Mcp-Session-Id', $session) | Out-Null }
        foreach ($h in $Header) {
            $parts = $h -split ':', 2
            if ($parts.Count -ne 2) { Stop-Export "a header needs a name and a value, like 'Authorization: Bearer ...'" }
            $request.Headers.TryAddWithoutValidation($parts[0].Trim(), $parts[1].Trim()) | Out-Null
        }
        try {
            $response = $client.SendAsync($request).GetAwaiter().GetResult()
        } catch {
            Stop-Export "cannot reach the server for ${name}: $($_.Exception.GetBaseException().Message)"
        }
        if (-not $response.IsSuccessStatusCode) {
            Stop-Export "the server refused ${name}: HTTP $([int]$response.StatusCode) $($response.ReasonPhrase)"
        }
        $values = $null
        if ($response.Headers.TryGetValues('Mcp-Session-Id', [ref]$values)) { $session = @($values)[0] }
        $content = $response.Content.ReadAsByteArrayAsync().GetAwaiter().GetResult()
        if ($keep) { $saved.Write($content, 0, $content.Length) }
    }
    return , $saved.ToArray()
}

if ($Url -and $Command) { Stop-Export 'give -Url or -Command, not both' }
if (-not $Url -and -not $Command) {
    Stop-Export "give -Command 'the command that starts the server' or -Url <address>; run Get-Help .\export.ps1 -Detailed"
}

$data = if ($Url) { Save-FromUrl } else { Save-FromCommand $Command }
if ($data.Length -eq 0) { Stop-Export 'the server sent nothing' }

$path = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Out)
$temporary = "$path.tmp"
[IO.File]::WriteAllBytes($temporary, $data)
Move-Item -LiteralPath $temporary -Destination $path -Force
[Console]::Error.WriteLine("Saved $Out")
