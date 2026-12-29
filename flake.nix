{
  description = "A ZFS-based network storage layer over iSCSI with CSI integration.";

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
        "aarch64-darwin"
        "x86_64-darwin"
      ];
      imports = [
        inputs.process-compose-flake.flakeModule
      ];
      perSystem =
        {
          # config,
          # self',
          # inputs',
          system,
          pkgs,
          ...
        }:
        let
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
          apps =
            let
              createApp = text: {
                type = "app";
                program = "${
                  pkgs.writeShellApplication {
                    name = "script";
                    inherit text;
                  }
                }/bin/script";
              };
              imageBuild =
                pkg: name:
                let
                  localImage = "localhost/${name}:${version}-${commitHashShort}";
                  remoteImage = "${containerRegistry}/${name}:${version}-${commitHashShort}";
                  remoteImageShort = "${containerRegistry}/${name}:${version}";
                in
                createApp ''
                  podman load < "$(nix build .#packages.${system}.${pkg} --print-out-paths)"
                  podman tag "${localImage}" "${remoteImage}"
                  podman tag "${localImage}" "${remoteImageShort}"
                '';
              imagePush =
                name:
                let
                  remoteImage = "${containerRegistry}/${name}:${version}-${commitHashShort}";
                  remoteImageShort = "${containerRegistry}/${name}:${version}";
                in
                createApp ''
                  podman push "${remoteImage}"
                  podman push "${remoteImageShort}"
                '';
            in
            {
              app = createApp ''
                # shellcheck disable=SC2068
                nix run .#packages.${system}.app -- $@
              '';
              app-img = createApp ''
                podman load < "$(nix build .#packages.${system}.app-img --print-out-paths)"
                # shellcheck disable=SC2068
                podman run --rm --network=host -it "localhost/zfsilo:${version}-${commitHashShort}"
              '';
              app-image-build = imageBuild "app-img" "zfsilo";
              app-image-push = imagePush "zfsilo";
              csi = createApp ''
                # shellcheck disable=SC2068
                nix run .#packages.${system}.csi -- $@
              '';
              csi-img = createApp ''
                podman load < "$(nix build .#packages.${system}.csi-img --print-out-paths)"
                # shellcheck disable=SC2068
                podman run --rm --network=host -it "localhost/zfsilo-csi:${version}-${commitHashShort}"
              '';
              csi-image-build = imageBuild "csi-img" "zfsilo-csi";
              csi-image-push = imagePush "zfsilo-csi";
              dev = createApp ''
                nix run .#nixosConfigurations.dev.host.config.microvm.declaredRunner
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
            dev = pkgs.callPackage ./nix/stacks/dev/cluster.nix {
              inherit nixpkgs;
              inherit system;
              microvm = inputs.microvm;
            };
          in
          {
            inherit dev;
          };
      };
    };
}
