# Home Manager module for schaefer: installs it and writes its config file.
#
#   programs.schaefer = {
#     enable = true;
#     settings = {
#       repo = "~/src/hm";
#       hosts.workbox.disabled = true;
#     };
#   };
self:
{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.programs.schaefer;
  toml = pkgs.formats.toml { };
in
{
  options.programs.schaefer = {
    enable = lib.mkEnableOption "schaefer, a TUI that keeps your home-manager hosts in sync";

    package = lib.mkOption {
      type = lib.types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      defaultText = lib.literalExpression "schaefer.packages.\${pkgs.stdenv.hostPlatform.system}.default";
      description = "The schaefer package to install.";
    };

    settings = lib.mkOption {
      type = toml.type;
      default = { };
      example = lib.literalExpression ''
        {
          repo = "~/src/hm";
          host_files = "machines/*/home.nix";
          hosts = {
            workbox.disabled = true;
            laptop = {
              ssh = "me@laptop.lan";
              repo = "~/src/hm";
            };
          };
        }
      '';
      description = ''
        Configuration written to {file}`$XDG_CONFIG_HOME/schaefer/config.toml`.
        Set only what differs from the defaults; `config.example.toml` in the
        schaefer repository lists all keys with their defaults.
        Nothing is written when this is empty; schaefer then uses its defaults.
      '';
    };
  };

  config = lib.mkIf cfg.enable {
    home.packages = [ cfg.package ];

    xdg.configFile."schaefer/config.toml" = lib.mkIf (cfg.settings != { }) {
      source = toml.generate "schaefer-config.toml" cfg.settings;
    };
  };
}
