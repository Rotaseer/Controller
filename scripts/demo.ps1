param(
    [ValidateSet("start", "status", "stop")]
    [string]$Action = "start",
    [switch]$DeleteCluster
)

$ErrorActionPreference = "Stop"
$ClusterName = "rotation-readiness"
$Root = Split-Path -Parent $PSScriptRoot
$Chart = Join-Path $Root "deploy/helm/credential-rotation-readiness"
$Sample = Join-Path $Root "deploy/demo/sample.yaml"
$KindConfig = Join-Path $Root "deploy/demo/kind.yaml"
$Image = "rotaseer:0.1.0"

function Invoke-Checked {
    param([string]$Program, [string[]]$Arguments)
    & $Program @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Program failed with exit code $LASTEXITCODE"
    }
}

function Require-Tools {
    foreach ($tool in @("docker", "kind", "kubectl", "helm")) {
        if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
            throw "Required command not found: $tool"
        }
    }
}

function Test-Cluster {
    $clusters = & kind get clusters
    if ($LASTEXITCODE -ne 0) { throw "Could not query Kind clusters." }
    return $clusters -contains $ClusterName
}

Require-Tools

if ($Action -eq "status") {
    if (-not (Test-Cluster)) {
        Write-Host "Kind cluster '$ClusterName' is not running."
        exit 0
    }
    & kubectl --context "kind-$ClusterName" get pods -A
    exit $LASTEXITCODE
}

if ($Action -eq "stop") {
    if (-not (Test-Cluster)) {
        Write-Host "Kind cluster '$ClusterName' is not running."
        exit 0
    }
    Invoke-Checked "kubectl" @("config", "use-context", "kind-$ClusterName")
    Invoke-Checked "helm" @("uninstall", "crr", "--namespace", "crr-system", "--ignore-not-found")
    & kubectl --context "kind-$ClusterName" delete namespace demo --ignore-not-found --wait=true
    if ($LASTEXITCODE -ne 0) { throw "Could not remove the demo namespace." }
    Invoke-Checked "helm" @("uninstall", "external-secrets", "--namespace", "external-secrets", "--ignore-not-found")
    & kubectl --context "kind-$ClusterName" delete namespace external-secrets --ignore-not-found --wait=true
    if ($LASTEXITCODE -ne 0) { throw "Could not remove the ESO namespace." }
    if ($DeleteCluster) {
        Invoke-Checked "kind" @("delete", "cluster", "--name", $ClusterName)
    } else {
        Write-Host "The cluster remains. Pass -DeleteCluster to remove the entire local cluster."
    }
    exit 0
}

& docker info *> $null
if ($LASTEXITCODE -ne 0) {
    throw "Docker is not running. Start Docker Desktop and run this command again."
}

if (-not (Test-Cluster)) {
    Invoke-Checked "kind" @("create", "cluster", "--name", $ClusterName, "--config", $KindConfig, "--wait", "120s")
}
Invoke-Checked "kubectl" @("config", "use-context", "kind-$ClusterName")

Invoke-Checked "helm" @("repo", "add", "external-secrets", "https://charts.external-secrets.io", "--force-update")
Invoke-Checked "helm" @("repo", "update", "external-secrets")
Invoke-Checked "helm" @("upgrade", "--install", "external-secrets", "external-secrets/external-secrets", "--version", "2.14.0", "--namespace", "external-secrets", "--create-namespace", "--set", "installCRDs=true", "--wait", "--timeout", "5m")
Invoke-Checked "kubectl" @("--context", "kind-$ClusterName", "apply", "-f", $Sample)
Invoke-Checked "kubectl" @("--context", "kind-$ClusterName", "wait", "--for=condition=Ready", "externalsecret/demo-database-credentials", "--namespace", "demo", "--timeout=180s")
Invoke-Checked "kubectl" @("--context", "kind-$ClusterName", "wait", "--for=condition=Ready", "externalsecret/demo-database-credentials", "--namespace", "demo-other", "--timeout=180s")
Invoke-Checked "kubectl" @("--context", "kind-$ClusterName", "rollout", "status", "deployment/demo-api", "--namespace", "demo", "--timeout=120s")
Invoke-Checked "docker" @("build", "--tag", $Image, $Root)
Invoke-Checked "kind" @("load", "docker-image", $Image, "--name", $ClusterName)
Invoke-Checked "helm" @("upgrade", "--install", "crr", $Chart, "--namespace", "crr-system", "--create-namespace", "--set", "image.repository=rotaseer", "--set", "image.tag=0.1.0", "--set", "refreshInterval=10s", "--set", "namespaces={demo,demo-other}", "--wait", "--timeout", "5m")
Invoke-Checked "kubectl" @("--context", "kind-$ClusterName", "rollout", "status", "deployment/crr-credential-rotation-readiness", "--namespace", "crr-system", "--timeout=180s")

Write-Host ""
Write-Host "Dashboard: http://127.0.0.1:8080"
Write-Host "Press Ctrl+C to stop port-forwarding; the cluster remains available."
& kubectl --context "kind-$ClusterName" port-forward --namespace crr-system service/crr-credential-rotation-readiness 8080:80
