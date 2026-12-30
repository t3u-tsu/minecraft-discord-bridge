{
  description = "Minecraft Discord Bridge in Go";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        package = pkgs.buildGoModule {
          pname = "minecraft-discord-bridge";
          version = "0.1.0";
          src = ./.;
          vendorHash = "sha256-xEr3iSRPN/aXjk2gO9d1D0sScqdLwU9WZcEFahts+co=";
          subPackages = [ "cmd/minecraft-discord-bridge" ];

          buildInputs = [ pkgs.sqlite ];
          env.CGO_ENABLED = 1;
        };
      in
      {
        formatter = pkgs.nixfmt-tree;

        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            go
            sqlite
            gcc
          ];

          env.CGO_ENABLED = 1;

          shellHook = ''
            echo "Minecraft Discord Bridge Development Environment"
          '';
        };

        packages.default = package;

        checks = {
          build = package;
          test = package.overrideAttrs (old: {
            pname = "${old.pname}-test";
            dontBuild = true;
            doCheck = true;
            checkPhase = ''
              runHook preCheck
              go vet ./...
              go test -race ./...
              runHook postCheck
            '';
            installPhase = ''
              touch $out
            '';
          });
        };
      }
    );
}
