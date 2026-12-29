{
  pkgs,
  version,
  bufCache,
  ...
}:
let
  protoc-gen-connect-openapi = pkgs.buildGoModule rec {
    pname = "protoc-gen-connect-openapi";
    version = "v0.19.0";
    src = pkgs.fetchgit {
      url = "https://github.com/sudorandom/protoc-gen-connect-openapi.git";
      rev = version;
      sha256 = "sha256-YMLPzrmp6xtWJY+iSyl9bTLn08auOlfEM7hs7V0Du7M=";
    };
    vendorHash = "sha256-auKQToKsNoCXrBxRK4jaozZTqC8cIsj1TSibvAhH64Q=";
  };
in
{

  shell = {
    packages = [
      pkgs.buf
      pkgs.protoc-gen-go
      pkgs.protoc-gen-connect-go
      protoc-gen-connect-openapi
    ];
  };
  package = pkgs.stdenv.mkDerivation {
    pname = "zfsilo-api";
    inherit version;
    src = pkgs.lib.fileset.toSource {
      root = ./.;
      fileset = pkgs.lib.fileset.unions [
        ./buf.yaml
        ./buf.lock
        ./buf.gen.yaml
        ./src
      ];
    };
    outputs = [
      "out"
      "bin"
      "go"
    ];
    nativeBuildInputs = [
      pkgs.buf
      pkgs.protoc-gen-go
      pkgs.protoc-gen-connect-go
      protoc-gen-connect-openapi
    ];
    buildPhase = ''
      runHook preBuild
      export HOME="$TMPDIR/home"
      export XDG_CACHE_HOME="$TMPDIR/cache"
      export XDG_CONFIG_HOME="$TMPDIR/config"
      mkdir -p "$HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"
      # buf requires a writable BUF_CACHE_DIR even on cache hits.
      cp -r "${bufCache}" "$TMPDIR/buf-cache"
      chmod -R u+w "$TMPDIR/buf-cache"
      export BUF_CACHE_DIR="$TMPDIR/buf-cache"
      rm -rf gen
      mkdir -p gen
      buf build -o gen/zfsilo.bin
      buf generate
      runHook postBuild
    '';
    installPhase = ''
      runHook preInstall
      cp -r ./gen $out/
      cp ./gen/zfsilo.bin $bin
      cp -r ./gen/go $go/
      runHook postInstall
    '';
    # mkDerivation, by default, will move man, info, and doc under
    # share. While this makes sense for linux packages, it does not
    # with our API packaging. We could in the future choose to
    # build this off first-principles (directly using derivation),
    # but the future is not now.
    # https://nixos.org/manual/nixpkgs/stable/#ssec-fixup-phase
    forceShare = [ "nothing" ];
  };
}
