[NanoVercel](../README.md) / [Documentation](README.md)

# Run the dashboard locally

Install Git, Go 1.24 or newer, Node.js 24 and npm. You can open the dashboard without a GitHub OAuth app, a domain or an AI key.

## Download the source

```sh
git clone --branch version/v1.1.0 https://github.com/SUNNYKUMAR1232/nanovercel-devops.git
cd nanovercel-devops
```

Choose your platform below. Both setup scripts install frontend packages, build the dashboard and compile the Go server. The state file lives outside the checkout so you can rebuild without replacing your settings.

## Linux and macOS

Use Bash in the repository root.

```bash
bash setup.sh
mkdir -p "$HOME/.nanovercel"
export NANOVERCEL_STATE="$HOME/.nanovercel/state.json"
export NANOVERCEL_PUBLIC_IP=127.0.0.1
read -rsp "Choose a local admin password: " NANOVERCEL_PASSWORD && echo
export NANOVERCEL_PASSWORD
./nanovercel
```

## Windows

Use PowerShell in the repository root.

```powershell
.\setup.ps1
New-Item -ItemType Directory -Force "$HOME\.nanovercel" | Out-Null
$env:NANOVERCEL_STATE = "$HOME\.nanovercel\state.json"
$env:NANOVERCEL_PUBLIC_IP = "127.0.0.1"
$env:NANOVERCEL_PASSWORD = (Get-Credential -UserName admin -Message "Choose a local admin password").GetNetworkCredential().Password
.\nanovercel.exe
```

## Verify your first sign-in

1. Leave the terminal running and open [http://localhost:9090](http://localhost:9090).
2. Sign in with **admin** and the password you entered. Use a nonempty password. Direct builds have no default password.
3. Open **Projects**. An empty project list is expected on a fresh instance.

Press Ctrl+C to stop the server. In a new shell, set the same environment variables again before starting the binary. You only need to rebuild after source changes.

**Next step** · [Prepare a Linux deployment host](server.md) or [run the development servers](development.md).
