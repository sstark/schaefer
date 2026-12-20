{
  description = "TUI for the herd of home-manager hosts: target bookmarks, checkouts, switches, tasks";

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
            fileset = lib.fileset.unions [ ./go.mod ./go.sum (lib.fileset.fileFilter (f: f.hasExt "go") ./.) ];
          };
          vendorHash = "sha256-B5hWPz1HBX68sxdxpRttqOfUIiF5s9L4z9bsnVo2DB4=";
          meta = {
            description = "TUI for the herd of home-manager hosts";
            homepage = "https://github.com/sstark/schaefer";
            mainProgram = "schaefer";
          };
        };
        default = schaefer;
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell { packages = [ pkgs.go pkgs.gopls ]; };
      });
    };
}
