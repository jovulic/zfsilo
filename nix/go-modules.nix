# Shared fixed-output Go module proxy cache for the four-module go.work workspace.
#
# Because go.work resolves divergent versions across api, app, csi and lib via
# MVS, this derivation caches only the workspace-selected versions. Every offline
# consumer must keep go.work and all four go.{mod,sum} files active (never
# GOWORK=off).
#
# An 8-character hash of go.work, go.work.sum and all module go.{mod,sum} files
# is embedded in `name` so dependency updates force a refetch instead of
# silently reusing a stale store path. To force a refetch when `name` has not
# changed, temporarily set `outputHash = pkgs.lib.fakeHash;` or pass `--rebuild`.
#
# Because go.sum does not checksum proxy `.info` files, upstream `.info` drift
# on proxy.golang.org can cause outputHash mismatches on cacheless CI while warm
# local stores keep passing. Also, pkgs.go.version is omitted from `name` to
# avoid refetch churn on Go patch bumps, so verify flake.lock bumps affecting
# pkgs.go locally with `--rebuild`.
{
  lib,
  stdenv,
  go,
  cacert,
}:
let
  manifestFiles = [
    ../go.work
    ../go.work.sum
    ../api/go.mod
    ../api/go.sum
    ../app/go.mod
    ../app/go.sum
    ../csi/go.mod
    ../csi/go.sum
    ../lib/go.mod
    ../lib/go.sum
  ];
  inputHash = builtins.substring 0 8 (
    builtins.hashString "sha256" (lib.concatStringsSep "\n" (map builtins.readFile manifestFiles))
  );
in
stdenv.mkDerivation {
  name = "zfsilo-go-modules-${inputHash}";
  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions manifestFiles;
  };
  nativeBuildInputs = [
    go
    cacert
  ];
  dontConfigure = true;
  dontFixup = true;

  buildPhase = ''
    set -euo pipefail
    export HOME="$TMPDIR/home"
    export GOPATH="$TMPDIR/go"
    export GOCACHE="$TMPDIR/go-cache"
    export GOENV=off
    export GOTOOLCHAIN=local
    export GOPROXY="https://proxy.golang.org"
    export GOSUMDB="sum.golang.org"
    export GOPRIVATE=""
    export GONOSUMDB=""
    export GIT_TERMINAL_PROMPT=0
    mkdir -p "$HOME" "$GOPATH" "$GOCACHE"

    modules=$(go list -m -f '{{if not .Main}}{{if .Replace}}{{if .Replace.Version}}{{.Replace.Path}}@{{.Replace.Version}}{{end}}{{else}}{{.Path}}@{{.Version}}{{end}}{{end}}' all)
    if [ -z "$modules" ]; then
      echo "error: go list -m returned no external modules" >&2
      exit 1
    fi

    printf '%s\n' "$modules" | xargs -r go mod download

    download_dir="$GOPATH/pkg/mod/cache/download"
    rm -rf "$download_dir/sumdb"
    find "$download_dir" -type f -name '*.lock' -delete
    find "$download_dir" -type f -path '*/@v/list' -delete
  '';

  installPhase = ''
    mkdir -p "$out/cache"
    cp -r "$GOPATH/pkg/mod/cache/download" "$out/cache/download"
  '';

  outputHashMode = "recursive";
  outputHashAlgo = "sha256";
  outputHash = "sha256-WCj4y8Pq8IIounM5BNPylbTMRQveW2CsiPCrzKuUDx8=";
}
