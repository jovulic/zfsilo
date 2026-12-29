{
  description = "A ZFS-based network storage layer over iSCSI and NVMe-oF TCP with CSI integration.";

  inputs = {
    nixpkgs.url = "nixpkgs/nixos-26.05";
    microvm = {
      url = "github:astro/microvm.nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    flake-parts = {
      url = "github:hercules-ci/flake-parts";
    };
    process-compose-flake = {
      url = "github:Platonic-Systems/process-compose-flake";
    };
    services-flake = {
      url = "github:juspay/services-flake";
    };
  };

  outputs =
    inputs@{
      self,
      nixpkgs,
      flake-parts,
      ...
    }:
    let
      version = nixpkgs.lib.strings.removeSuffix "\n" (builtins.readFile ./version.txt);
      commitHashShort = if (builtins.hasAttr "shortRev" self) then self.shortRev else self.dirtyShortRev;
      containerRegistry = "ghcr.io/jovulic";
    in
    flake-parts.lib.mkFlake { inherit inputs; } {
      systems = [
        "x86_64-linux"
        "aarch64-linux"
      ];
      imports = [
        inputs.process-compose-flake.flakeModule
      ];
      perSystem =
        {
          system,
          pkgs,
          ...
        }:
        let
          fs = pkgs.lib.fileset;
          goModules = pkgs.callPackage ./nix/go-modules.nix { };
          bufCache = pkgs.callPackage ./nix/buf-cache.nix { };
          api = pkgs.callPackage ./api {
            inherit version bufCache;
          };
          app = pkgs.callPackage ./app {
            inherit version commitHashShort goModules;
          };
          csi = pkgs.callPackage ./csi {
            inherit version commitHashShort goModules;
          };

          goWorkspaceManifests = [
            ./go.work
            ./go.work.sum
            ./api/go.mod
            ./api/go.sum
            ./app/go.mod
            ./app/go.sum
            ./csi/go.mod
            ./csi/go.sum
            ./lib/go.mod
            ./lib/go.sum
          ];
          allGoFiles = fs.fileFilter (f: f.hasExt "go");
          goTestFilesets = {
            app = goWorkspaceManifests ++ [
              ./api/api.go
              ./api/gen/go
              ./api/gen/openapi/zfsilo/v1
              (allGoFiles ./app)
              (allGoFiles ./lib)
            ];
            csi = goWorkspaceManifests ++ [
              ./api/gen/go
              (allGoFiles ./csi)
              (allGoFiles ./lib)
            ];
            lib = goWorkspaceManifests ++ [
              (allGoFiles ./lib)
            ];
          };
          goLintConfigs = {
            app = ./app/.golangci.yaml;
            csi = ./csi/.golangci.yaml;
            lib = ./lib/.golangci.yaml;
          };
          offlineGoEnv = ''
            export HOME="$TMPDIR/home"
            export GOCACHE="$TMPDIR/go-cache"
            export GOPATH="$TMPDIR/go"
            export XDG_CACHE_HOME="$TMPDIR/cache"
            export XDG_CONFIG_HOME="$TMPDIR/config"
            export GOPROXY="file://${goModules}/cache/download"
            export GOSUMDB=off
            export GOTOOLCHAIN=local
            export GOENV=off
            export GOFLAGS="-mod=readonly"
            mkdir -p "$HOME" "$GOCACHE" "$GOPATH" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"
          '';
          mkGoTestCheck =
            mod: extraFlags:
            pkgs.stdenv.mkDerivation {
              name = "zfsilo-go-test-${mod}";
              src = fs.toSource {
                root = ./.;
                fileset = fs.unions goTestFilesets.${mod};
              };
              nativeBuildInputs = [ pkgs.go ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                ${offlineGoEnv}
                (cd ${mod} && go test ${extraFlags} -short ./...)
              '';
              installPhase = ''
                touch "$out"
              '';
            };
          mkGoLintCheck =
            mod:
            pkgs.stdenv.mkDerivation {
              name = "zfsilo-go-lint-${mod}";
              src = fs.toSource {
                root = ./.;
                fileset = fs.unions (goTestFilesets.${mod} ++ [ goLintConfigs.${mod} ]);
              };
              nativeBuildInputs = [
                pkgs.go
                pkgs.golangci-lint
              ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                ${offlineGoEnv}
                export GOLANGCI_LINT_CACHE="$TMPDIR/golangci-lint-cache"
                mkdir -p "$GOLANGCI_LINT_CACHE"
                (cd ${mod} && golangci-lint run)
              '';
              installPhase = ''
                touch "$out"
              '';
            };
          nonGenGoFiles =
            dir:
            fs.difference (fs.fileFilter (f: f.hasExt "go") dir) (
              fs.fileFilter (f: f.name == "wire_gen.go" || pkgs.lib.hasSuffix "_string.go" f.name) dir
            );
        in
        {
          _module.args.pkgs = import nixpkgs {
            inherit system;
            config.allowUnfree = true;
          };
          devShells.default = pkgs.mkShell {
            packages = [
              pkgs.git
              pkgs.bash
              pkgs.just
              pkgs.go
              pkgs.toybox
              pkgs.openssh
              pkgs.podman
              pkgs.golangci-lint
              pkgs.nixfmt
              pkgs.alloy6
              pkgs.openspec
            ]
            ++ api.shell.packages
            ++ app.shell.packages
            ++ csi.shell.packages;

            OPENSPEC_TELEMETRY = "0";
          };
          formatter = pkgs.nixfmt-tree;
          packages = {
            api = api.package;
            app = app.packages.binary;
            app-img = app.packages.image;
            csi = csi.packages.binary;
            csi-img = csi.packages.image;
          };
          checks = {
            api = api.package;
            app = app.packages.binary;
            app-img = app.packages.image;
            csi = csi.packages.binary;
            csi-img = csi.packages.image;
            api-gen-diff = pkgs.stdenv.mkDerivation {
              name = "zfsilo-api-gen-diff";
              src = fs.toSource {
                root = ./.;
                fileset = fs.unions [
                  ./api/gen/go
                  ./api/gen/openapi
                ];
              };
              nativeBuildInputs = [ pkgs.diffutils ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                diff -ru "${api.package}/go" ./api/gen/go
                diff -ru "${api.package}/openapi" ./api/gen/openapi
              '';
              installPhase = ''
                touch "$out"
              '';
            };
            fmt = pkgs.stdenv.mkDerivation {
              name = "zfsilo-fmt";
              src = fs.toSource {
                root = ./.;
                fileset = fs.unions [
                  (fs.fileFilter (f: f.hasExt "nix") ./.)
                  ./api/api.go
                  (fs.difference (nonGenGoFiles ./app) ./app/internal/converter/impl)
                  (nonGenGoFiles ./csi)
                  (nonGenGoFiles ./lib)
                ];
              };
              nativeBuildInputs = [
                pkgs.nixfmt
                pkgs.go
              ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                find . -type f -name '*.nix' -exec nixfmt --check {} +
                unfmt=$(find . -type f -name '*.go' -exec gofmt -l {} +)
                if [ -n "$unfmt" ]; then
                  echo "error: unformatted Go files:" >&2
                  echo "$unfmt" >&2
                  exit 1
                fi
              '';
              installPhase = ''
                touch "$out"
              '';
            };
            openspec = pkgs.stdenv.mkDerivation {
              name = "zfsilo-openspec";
              src = fs.toSource {
                root = ./.;
                fileset = ./openspec;
              };
              nativeBuildInputs = [ pkgs.openspec ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                export HOME="$TMPDIR/home"
                export XDG_CACHE_HOME="$TMPDIR/cache"
                export XDG_CONFIG_HOME="$TMPDIR/config"
                export OPENSPEC_TELEMETRY=0
                export DO_NOT_TRACK=1
                export CI=true
                mkdir -p "$HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"
                openspec validate --all --strict --no-interactive < /dev/null
              '';
              installPhase = ''
                touch "$out"
              '';
            };
            buf-lint = pkgs.stdenv.mkDerivation {
              name = "zfsilo-buf-lint";
              src = fs.toSource {
                root = ./api;
                fileset = fs.unions [
                  ./api/buf.yaml
                  ./api/buf.lock
                  ./api/src
                ];
              };
              nativeBuildInputs = [ pkgs.buf ];
              dontConfigure = true;
              dontFixup = true;
              buildPhase = ''
                set -euo pipefail
                export HOME="$TMPDIR/home"
                export XDG_CACHE_HOME="$TMPDIR/cache"
                export XDG_CONFIG_HOME="$TMPDIR/config"
                mkdir -p "$HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"
                # buf requires a writable BUF_CACHE_DIR even on cache hits.
                cp -r "${bufCache}" "$TMPDIR/buf-cache"
                chmod -R u+w "$TMPDIR/buf-cache"
                export BUF_CACHE_DIR="$TMPDIR/buf-cache"
                buf lint
              '';
              installPhase = ''
                touch "$out"
              '';
            };
            go-test-app = mkGoTestCheck "app" ''-tags "json1"'';
            go-test-csi = mkGoTestCheck "csi" "";
            go-test-lib = mkGoTestCheck "lib" "";
            go-lint-app = mkGoLintCheck "app";
            go-lint-csi = mkGoLintCheck "csi";
            go-lint-lib = mkGoLintCheck "lib";
          };
          apps =
            let
              createApp = description: text: {
                type = "app";
                meta = {
                  inherit description;
                };
                program = "${
                  pkgs.writeShellApplication {
                    name = "script";
                    inherit text;
                  }
                }/bin/script";
              };
              imageBuild =
                imagePkg: name:
                let
                  localImage = "localhost/${name}:${version}-${commitHashShort}";
                  remoteImage = "${containerRegistry}/${name}:${version}-${commitHashShort}";
                  remoteImageShort = "${containerRegistry}/${name}:${version}";
                in
                createApp "Load and tag the ${name} OCI image in Podman" ''
                  podman load < "${imagePkg}"
                  podman tag "${localImage}" "${remoteImage}"
                  podman tag "${localImage}" "${remoteImageShort}"
                '';
              imagePush =
                name:
                let
                  remoteImage = "${containerRegistry}/${name}:${version}-${commitHashShort}";
                  remoteImageShort = "${containerRegistry}/${name}:${version}";
                in
                createApp "Push the ${name} OCI image tags to ${containerRegistry}" ''
                  podman push "${remoteImage}"
                  podman push "${remoteImageShort}"
                '';
            in
            {
              app = createApp "Run the zfsilo control-plane binary" ''
                # shellcheck disable=SC2068
                nix run .#packages.${system}.app -- $@
              '';
              app-img = createApp "Load and run the zfsilo OCI image in Podman" ''
                podman load < "${app.packages.image}"
                # shellcheck disable=SC2068
                podman run --rm --network=host -it "localhost/zfsilo:${version}-${commitHashShort}"
              '';
              app-image-build = imageBuild app.packages.image "zfsilo";
              app-image-push = imagePush "zfsilo";
              csi = createApp "Run the zfsilo-csi driver binary" ''
                # shellcheck disable=SC2068
                nix run .#packages.${system}.csi -- $@
              '';
              csi-img = createApp "Load and run the zfsilo-csi OCI image in Podman" ''
                podman load < "${csi.packages.image}"
                # shellcheck disable=SC2068
                podman run --rm --network=host -it "localhost/zfsilo-csi:${version}-${commitHashShort}"
              '';
              csi-image-build = imageBuild csi.packages.image "zfsilo-csi";
              csi-image-push = imagePush "zfsilo-csi";
              dev = createApp "Start the nested MicroVM dev host" ''
                nix run .#nixosConfigurations.dev.config.microvm.declaredRunner
              '';
            };
          process-compose."dev-stack" = {
            imports = [
              inputs.services-flake.processComposeModules.default
              ./nix/stacks/dev
            ];
          };
        };
      flake = {
        nixosConfigurations =
          let
            system = "x86_64-linux";
            pkgs = import nixpkgs {
              inherit system;
              config.allowUnfree = true;
            };
            dev = pkgs.callPackage ./nix/stacks/dev/host.nix {
              inherit nixpkgs system;
              microvm = inputs.microvm;
            };
          in
          {
            inherit dev;
          };
      };
    };
}
