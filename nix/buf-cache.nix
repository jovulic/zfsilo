# Deterministic fixed-output Buf cache populated strictly from api/buf.lock.
#
# When adding a new Buf dependency to api/buf.yaml and api/buf.lock, add a
# matching import to the synthetic src/dep.proto below; the post-fetch check
# verifies every locked name, commit and digest exists under $out/v3/modules.
#
# Re-check the v3/commitlocks and v3/modulelocks cleanup paths and module layout
# whenever pkgs.buf is upgraded in flake.lock. To force a refetch when `name` has
# not changed, temporarily set `outputHash = pkgs.lib.fakeHash;` or pass
# `--rebuild`.
{
  lib,
  stdenv,
  buf,
  cacert,
  yq-go,
}:
let
  inputHash = builtins.substring 0 8 (
    builtins.hashString "sha256" "${builtins.readFile ../api/buf.lock}\n${buf.version}"
  );
in
stdenv.mkDerivation {
  name = "zfsilo-buf-cache-${inputHash}";
  src = lib.fileset.toSource {
    root = ../api;
    fileset = ../api/buf.lock;
  };
  nativeBuildInputs = [
    buf
    cacert
    yq-go
  ];
  dontConfigure = true;
  dontFixup = true;

  buildPhase = ''
    set -euo pipefail
    export HOME="$TMPDIR/home"
    export XDG_CACHE_HOME="$TMPDIR/cache"
    export XDG_CONFIG_HOME="$TMPDIR/config"
    mkdir -p "$HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME" "$TMPDIR/work/src" "$TMPDIR/buf-cache"

    cp buf.lock "$TMPDIR/work/buf.lock"

    {
      echo "version: v2"
      echo "modules:"
      echo "  - path: src"
      echo "deps:"
      yq -r '.deps[].name | "  - " + .' buf.lock
    } > "$TMPDIR/work/buf.yaml"

    cat > "$TMPDIR/work/src/dep.proto" <<'EOF'
    syntax = "proto3";
    package dep;
    import "buf/validate/validate.proto";
    message Dep {
      string id = 1 [(buf.validate.field).string.min_len = 1];
    }
    EOF

    (cd "$TMPDIR/work" && BUF_CACHE_DIR="$TMPDIR/buf-cache" buf build -o /dev/null)

    rm -rf "$TMPDIR/buf-cache/v3/commitlocks" "$TMPDIR/buf-cache/v3/modulelocks"

    count=0
    while IFS=$'\t' read -r name commit digest; do
      [ -n "$name" ] || continue
      count=$((count + 1))
      if [[ ! "$digest" =~ ^[a-z0-9]+:[0-9a-f]+$ ]]; then
        echo "error: unexpected digest format in buf.lock for $name: $digest" >&2
        exit 1
      fi
      digest_type="''${digest%%:*}"
      mod_dir="$TMPDIR/buf-cache/v3/modules/''${digest_type}/''${name}/''${commit}"
      if [ ! -f "$mod_dir/module.yaml" ] || [ ! -d "$mod_dir/files" ]; then
        echo "error: missing cached Buf module for $name@$commit ($digest) at $mod_dir" >&2
        exit 1
      fi
    done < <(yq -r '.deps[] | [.name, .commit, .digest] | @tsv' buf.lock)

    if [ "$count" -eq 0 ]; then
      echo "error: parsed zero dependencies from api/buf.lock" >&2
      exit 1
    fi
  '';

  installPhase = ''
    cp -r "$TMPDIR/buf-cache" "$out"
  '';

  outputHashMode = "recursive";
  outputHashAlgo = "sha256";
  outputHash = "sha256-29kau4Cb0TN2wzV7ZaaZoDpFvYWYSmI289ovDiT3txA=";
}
