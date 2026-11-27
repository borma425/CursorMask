# Install and Test Cursor++ on Windows

Cursor++ (CCursor) lets the Cursor desktop editor use your own model provider. This is called **Bring Your Own Key**, or **BYOK**. The installer modifies your local Cursor files and takes backups. Cursor updates can affect compatibility, so check your build before installation and run a real chat afterward. [Cursor++ project](https://github.com/CometixSpace/CCursor)

Downloading the project gives you the source files. Start by checking what is already installed. Use the published package if Cursor++ needs installation, then set up your own provider if needed. You can follow the steps below or hand this file to an [AI assistant with access to your Windows PC](#install-with-an-ai-assistant).

To share the instructions, send this Markdown file and the [Setup release link](https://github.com/borma425/CCursor/releases/latest). Keep your installed editor profile, provider configuration, and API keys private.

## 1. Prepare Windows

1. Look for **Cursor** in the Windows Start menu. Open the existing copy and check **Help > About** for its version. If it already has a **Cursor++** sidebar panel, start at [Add a model provider](#3-add-a-model-provider) and verify the existing installation there.
2. If Cursor is missing, choose its Windows **User** installer for your system type, x64 or ARM64. Sign in to Cursor and finish its initial setup. [Cursor downloads](https://cursor.com/download)
3. If you need to run the installer, open **PowerShell** from the Start menu and run these two version checks before downloading Node.js.

```powershell
node --version
npx.cmd --version
```

Reuse Node.js if it is version 18 or newer and `npx.cmd` works. If neither command is found, reopen PowerShell once in case Node.js was recently installed. If you still lack a usable Node.js and npm installation, install a supported **Node.js LTS** release with npm. [Node.js downloads](https://nodejs.org/en/download) · [Cursor++ package requirements](https://www.npmjs.com/package/@cometix/ccursor/v/0.0.17)

## 2. Check compatibility and install Cursor++

Use this section when Cursor++ needs to be installed. Save your work and close all Cursor windows. Run this compatibility check from PowerShell.

```powershell
npx.cmd "@cometix/ccursor@0.0.17" check
```

On the first run, npm may ask to download the package. Confirm that it lists `@cometix/ccursor@0.0.17`. Check that the printed `Cursor:` path points to the installation you want to use. Continue when you see `All patch targets matchable`. If a required patch target is missing, stop at the check and look up the exact Cursor version and message in the project's issue tracker. [Installer check](https://github.com/CometixSpace/CCursor/blob/main/installer/src/check.js) · [Issue tracker](https://github.com/CometixSpace/CCursor/issues)

```powershell
npx.cmd "@cometix/ccursor@0.0.17" install
npx.cmd "@cometix/ccursor@0.0.17" status
```

Look for `Installation complete!` and `Extension installed`, plus the applicable renderer and Agent Host checks in the status output. Reopen Cursor from the Start menu. Open the **Cursor++** panel from the sidebar. [Installer status](https://github.com/CometixSpace/CCursor/blob/main/installer/src/status.js)

## 3. Add a model provider

Get the API URL and your own key from the provider you want to use. Treat `%USERPROFILE%\.ccursor\providers.json` as private because it contains the key. [Provider configuration](https://github.com/CometixSpace/CCursor/blob/main/README.md#configuration)

If the panel already has a provider and model you want to use, go straight to [Check the connection](#4-check-the-connection).

1. Download and open `CCursor-Setup-x64.exe` or `CCursor-Setup-arm64.exe` from [Releases](https://github.com/borma425/CCursor/releases/latest), depending on your PC. Select **Gateways → Add gateway**, then choose **OpenAI**, **Anthropic**, **Google**, **Azure OpenAI**, or **AWS Bedrock**. Use **Auto-detect** for another compatible gateway. Enter a name, your provider's URL, and your own key. Select **Save & refresh**.
2. If the app opens **Advanced settings**, choose **Responses** or **Chat Completions** as specified by your provider, then select **Save & refresh** again. For Azure OpenAI, enter the v1 resource URL and the deployment name. For AWS Bedrock, use a Mantle URL and a Bedrock API key. [Azure OpenAI v1](https://learn.microsoft.com/en-us/azure/foundry/openai/api-version-lifecycle) · [Bedrock Mantle](https://docs.aws.amazon.com/bedrock/latest/userguide/inference-chat-completions.html)
3. To configure a provider through the Cursor++ sidebar instead, use its fetch-models control and choose a chat model by its exact API model ID. Enter a display name and set the context and output limits using the provider's documentation. [Cursor++ model configuration](https://github.com/CometixSpace/CCursor/blob/main/Cursor%2B%2B/src/ui/components/model-card.tsx)
4. In Cursor++, click **Enable BYOK**. Open a new chat and choose a model. The chat test below verifies that the key works for model requests and that the selected API type is correct.

## 4. Check the connection

1. With Cursor open, run the health check below. If you changed the port, replace `39831` with the port shown in Cursor++. A response with `ok` set to `True` confirms the local server is responding. [Cursor++ server defaults](https://github.com/CometixSpace/CCursor/blob/main/Cursor%2B%2B/src/server/data/defaults.ts)

   ```powershell
   Invoke-RestMethod -Uri 'http://127.0.0.1:39831/health'
   ```

2. Confirm that the sidebar shows **BYOK Mode: ON** and that the model is selected in chat. Send `Reply with exactly OK. You do not need tools.` A complete `OK` reply verifies the path from the editor through Cursor++ to the provider and back.

## 5. Test the five chat modes

Run the following PowerShell commands once to create a fresh test folder. Open the printed path through **File > Open Folder** in Cursor. Use a new chat for each test, choose the indicated mode, and keep the same model selected. [Cursor chat modes](https://cursor.com/help/ai-features/agent) · [Multitask](https://cursor.com/changelog/04-24-26)

```powershell
$testFolder = Join-Path $env:TEMP ('ccursor-test-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $testFolder | Out-Null
'PLACEHOLDER' | Set-Content (Join-Path $testFolder 'result.txt')
'before plan' | Set-Content (Join-Path $testFolder 'plan-target.txt')
foreach ($name in @('input', 'ask-evidence', 'parallel-left', 'parallel-right')) {
    ('TEST_' + [guid]::NewGuid().ToString('N')) | Set-Content (Join-Path $testFolder "${name}.txt")
}
@'
const subtotal = 8
const fee = 2
console.log(subtotal - fee)
'@ | Set-Content -Encoding ascii (Join-Path $testFolder 'debug-probe.js')
$testFolder
```

| Mode | What to do | What counts as a pass |
|---|---|---|
| **Agent** | Ask it to read the only line in `input.txt` and copy it into `result.txt` using the file tools. Keep the value out of your prompt. | Both files contain the same line. The chat shows the read and edit. |
| **Plan** | Ask for a plan to replace `before plan` in `plan-target.txt` with `plan verified`. Check the file, then click **Build**. | Cursor shows a reviewable plan. The file contains `before plan` until Build and `plan verified` afterward. |
| **Ask** | Ask for the exact line in `ask-evidence.txt` without editing it. | The reply matches the file and the chat shows a read. |
| **Debug** | Explain that `node debug-probe.js` prints `6` and you expect `10`. Allow logging in the test script. Run the script when prompted, press **Proceed**, and rerun after the fix. Choose **Mark as fixed** once verified. | The debug log records the initial result. The agent uses it to fix the calculation, the second run prints `10`, and the agent removes the temporary logging. |
| **Multitask** | Ask for two parallel read-only subagents. Assign one to `parallel-left.txt` and the other to `parallel-right.txt`. Ask for both exact lines. | The chat shows two completed subagents and returns both distinct markers. |

To run the Debug test script from the same PowerShell window, use this command.

```powershell
node (Join-Path $testFolder 'debug-probe.js')
```

### Observed results on Linux

On November 27, 2026, Cursor `3.24.12` with Cursor++ `0.0.17` passed all five modes using an OpenAI Responses-compatible gateway in a temporary Linux workspace. Agent produced a byte-for-byte match, Plan edited the target after **Build**, and Ask returned the exact marker. Debug traced the same calculation error in a Python script, changed the result from `6` to `10`, and removed its instrumentation. Multitask launched two Explorer subagents concurrently and returned both correct markers. The Windows checks above let you verify the same workflows on your installation.

## Install with an AI assistant

Give the assistant this whole Markdown file and paste the request below. An assistant with PowerShell access to your Windows PC can run the installer and its checks. Desktop access lets it open Cursor, configure the non-secret fields, and run the chat tests. In a text-only chat, follow the guide's commands yourself.

```text
Use the attached Windows Installation Guide to install and verify Cursor++ on my Windows PC. Perform the steps you can with your tools.

1. Confirm you are operating on my Windows PC. Run the read-only inventory below before downloading anything. Locate my existing Cursor from the running process or Start menu if it is outside the listed paths. Record the versions and paths you find. If there are several copies, identify the one I use before choosing an install target.
2. If Cursor++ appears to be installed, open that copy, check its panel, and proceed to steps 5 and 6 to verify the existing setup. Reuse a working version, even if it differs from the example version. Diagnose incomplete files, existing patches, or a configuration problem before downloading or reinstalling anything. Install Cursor only if it is missing. Run the Node.js and npx.cmd version checks when the installer is needed. Install Node.js with npm only if no usable installation is available. Close Cursor normally after any open work has been saved before patching it.
3. Run npx.cmd "@cometix/ccursor@0.0.17" check. Read the actual output and verify the Cursor directory. The install step requires the message All patch targets matchable. If it fails, report the exact Cursor version and failing check and look up a compatible fix before continuing.
4. After the check passes, run npx.cmd "@cometix/ccursor@0.0.17" install and then npx.cmd "@cometix/ccursor@0.0.17" status. Read the status and reopen Cursor after installation. If a sign-in or Windows permission dialog needs my input, bring it to my attention and continue after I complete it.
5. Reuse a working provider and model that I want to keep. If a new provider is needed, use **Gateways → Add gateway** in Cursor++ Setup or use the Cursor++ sidebar. I will enter the URL and my own API key. Use the provider's documentation if the model catalog needs a manual API type. Keep keys out of chat, commands, logs, and the report. Never read or copy an existing API key or another user's editor profile.
6. Once the provider is ready, enable BYOK if needed, run the local health check, and send the short chat test. Use the guide's troubleshooting steps if a check fails. If you have desktop access, test Agent, Plan and Build, Ask, Debug, and Multitask in the temporary test folder. Keep the tests outside my real projects.
7. Report what you reused or installed, the versions, the checks and tests you actually observed, and any blocker that remains. If you lack terminal or desktop access, give me the exact next command or click I need. Verify chat separately from installer status.
```

### Read-only inventory

Run this in PowerShell before running `npx.cmd` with a package name. That gives the assistant a chance to reuse a working installation before npm downloads an installer. An extension manifest or backup is evidence of a previous installation attempt. Use the panel and chat check to verify that it works. [Installer path detection](https://github.com/CometixSpace/CCursor/blob/main/installer/src/detect.js)

```powershell
Get-Command -Name node.exe, npx.cmd, cursor -ErrorAction SilentlyContinue |
    Select-Object Name, Source

$cursorRoots = @(
    (Join-Path $env:LOCALAPPDATA 'Programs\Cursor\resources\app')
    (Join-Path $env:ProgramFiles 'Cursor\resources\app')
    (Join-Path $env:USERPROFILE 'scoop\apps\cursor\current\resources\app')
)
if (${env:ProgramFiles(x86)}) {
    $cursorRoots += Join-Path ${env:ProgramFiles(x86)} 'Cursor\resources\app'
}
if ($env:CCURSOR_CURSOR_ROOT) {
    $cursorRoots = @($env:CCURSOR_CURSOR_ROOT) + $cursorRoots
}

foreach ($root in ($cursorRoots | Select-Object -Unique)) {
    $product = Join-Path $root 'product.json'
    $desktop = Join-Path $root 'out\vs\workbench\workbench.desktop.main.js'
    if ((Test-Path -LiteralPath $product) -and (Test-Path -LiteralPath $desktop)) {
        $cursor = Get-Content -Raw -LiteralPath (Join-Path $root 'package.json') | ConvertFrom-Json
        $extensionDir = Join-Path $root 'extensions\cursor2plus'
        $extension = Join-Path $extensionDir 'package.json'
        $plusVersion = if (Test-Path -LiteralPath $extension) {
            (Get-Content -Raw -LiteralPath $extension | ConvertFrom-Json).version
        }
        [pscustomobject]@{
            CursorVersion = $cursor.version
            CursorAppDirectory = $root
            CursorPlusPlusFilesPresent = (Test-Path -LiteralPath $extensionDir)
            CursorPlusPlusVersion = $plusVersion
            PatchBackupsPresent = [bool](Get-ChildItem -LiteralPath $root -Filter 'product.json.backup-byok-*')
        }
    }
}
```

## Troubleshooting

| Symptom | What to check |
|---|---|
| PowerShell cannot find `node` or `npx.cmd` | Close and reopen PowerShell after installing Node.js. Run the two version checks again. |
| The installer cannot find Cursor | Confirm Cursor is installed for your user. For a custom installation, point PowerShell to its `resources\app` directory with `$env:CCURSOR_CURSOR_ROOT = 'D:\Apps\Cursor\resources\app'`, replacing the example path. Run `check` again in the same window. [Installer path detection](https://github.com/CometixSpace/CCursor/blob/main/installer/src/detect.js) |
| Sign-in finishes in the browser but Cursor still asks you to sign in | In Cursor++, choose **Switch to Official** to turn BYOK off. Restart Cursor and start a new sign-in from the editor. Enable BYOK after the account appears. [Cursor++ troubleshooting](https://github.com/CometixSpace/CCursor/blob/main/README.md#troubleshooting) |
| The model is visible but chat says `Reconnecting` or `Server error` | Open **Cursor Settings > Network > HTTP Compatibility Mode**, choose **HTTP/1.1**, fully close Cursor, and reopen it. Try the short chat again. This resolved the HTTP/2 failure in the Linux test. A separate report documents an Agent timeout on Windows with Cursor `3.30.8` and Cursor++ `0.0.17`. [Cursor network settings](https://cursor.com/help/troubleshooting/network) · [Windows timeout report](https://github.com/CometixSpace/CCursor/issues/42) |
| The model list is empty or requests return `401` | Fetch the model list again. Verify the Base URL, key, exact model ID, and model toggle in the Cursor++ panel. |
| A short chat keeps summarizing its context | Check that the model has a positive **Context Token Limit**. A missing value caused repeated summarization in the Linux Debug test. A local budget of `64000` resolved it for the tested model. |

## Update Cursor++ Setup

Open **Setup** and choose **Check for updates**. If a new version is available, choose **Install update**. The app verifies the download, replaces its executable and restarts. Keep the app in a folder where you can write files, such as Documents.

### Publish a release

Build from the `Windows-Setup` folder with Go 1.22 or later installed. Substitute your own public GitHub repository and increment the version for each release.

```sh
./build-release.sh 1.1.0 OWNER/REPO
```

Create a stable GitHub release tagged `v1.1.0` and attach the three executables from the `release` folder with their original names. Distribute this first GitHub-enabled build to users. For the next release, rebuild for the same repository with a higher version and publish it as the latest stable release. Builds made without a repository show that their update channel is unavailable. If the repository is private, download updates from its Releases page while signed in. [GitHub Releases API](https://docs.github.com/en/rest/releases/releases#get-the-latest-release)

## Remove Cursor++

Save your work and close Cursor. Use the same Cursor installation path you checked during setup. The uninstaller removes the extension and restores the application files from its backups. Provider settings remain in `%USERPROFILE%\.ccursor`. [Uninstaller source](https://github.com/CometixSpace/CCursor/blob/main/installer/src/uninstall.js)

```powershell
npx.cmd "@cometix/ccursor@0.0.17" uninstall
```
