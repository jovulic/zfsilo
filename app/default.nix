{
  pkgs,
  version,
  commitHashShort,
  goModules,
  ...
}:
let
  fs = pkgs.lib.fileset;
  nonTestGoFiles = fs.fileFilter (f: f.hasExt "go" && !(pkgs.lib.hasSuffix "_test.go" f.name));
in
{
  shell = {
    packages = [
      pkgs.go
      pkgs.wire
      pkgs.sqlite
      pkgs.goverter
    ];
  };
  packages =
    let
      stamp = "${version}-${commitHashShort}";
      app = pkgs.stdenv.mkDerivation {
        pname = "zfsilo";
        version = stamp;
        src = fs.toSource {
          root = ../.;
          fileset = fs.unions [
            ../go.work
            ../go.work.sum
            ../api/go.mod
            ../api/go.sum
            ../api/api.go
            ../api/gen/go
            ../api/gen/openapi/zfsilo/v1
            ../app/go.mod
            ../app/go.sum
            (nonTestGoFiles ../app)
            ../csi/go.mod
            ../csi/go.sum
            ../lib/go.mod
            ../lib/go.sum
            (nonTestGoFiles ../lib)
          ];
        };

        nativeBuildInputs = [
          pkgs.go
        ];
        configurePhase = ''
          runHook preConfigure
          export HOME="$TMPDIR/home"
          export GOCACHE="$TMPDIR/go-cache"
          export GOPATH="$TMPDIR/go"
          export GOPROXY="file://${goModules}/cache/download"
          export GOSUMDB=off
          export GOTOOLCHAIN=local
          export GOENV=off
          export GOFLAGS="-mod=readonly"
          mkdir -p "$HOME" "$GOCACHE" "$GOPATH"
          runHook postConfigure
        '';
        buildPhase = ''
          runHook preBuild

          go build -tags "json1" -trimpath -ldflags="-X main.Version=${stamp}" -v -o zfsilo ./app

          runHook postBuild
        '';
        installPhase = ''
          runHook preInstall

          mkdir -p $out/bin
          install -m 755 zfsilo $out/bin/

          runHook postInstall
        '';
      };
    in
    {
      binary = app;
      image = pkgs.dockerTools.buildImage {
        name = "zfsilo";
        tag = stamp;
        copyToRoot = [
          app
          pkgs.cacert # required for ssl/tls to work in go
          pkgs.iana-etc # required for go dns lookups
        ];
        config = {
          Cmd = [ "/bin/zfsilo" ];
        };
      };
    };
}
