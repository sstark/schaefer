{
  description = "Keep your home-manager herd in sync, with jj and Task";

  inputs.nixpkgs.url = "nixpkgs/nixos-26.11";

  outputs = { self, nixpkgs }:
    let
      inherit (nixpkgs) lib;
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      forAllSystems = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (pkgs: rec {
        schaefer = pkgs.buildGoModule {
          pname = "schaefer";
          version = "0.1.0";
          src = lib.fileset.toSource {
            root = ./.;
            # config.example.toml: the tests check its defaults
            fileset = lib.fileset.unions [ ./go.mod ./go.sum ./config.example.toml (lib.fileset.fileFilter (f: f.hasExt "go") ./.) ];
          };
          vendorHash = "sha256-B5hWPz1HBX68sxdxpRttqOfUIiF5s9L4z9bsnVo2DB4=";
          meta = {
            description = "Keep your home-manager herd in sync, with jj and Task";
            homepage = "https://github.com/sstark/schaefer";
            mainProgram = "schaefer";
          };
        };
        default = schaefer;
      });

      # Both names are in use: homeModules is the newer convention.
      homeManagerModules.default = import ./hm-module.nix self;
      homeModules.default = self.homeManagerModules.default;

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell { packages = [ pkgs.go pkgs.gopls ]; };
      });
    };
}
