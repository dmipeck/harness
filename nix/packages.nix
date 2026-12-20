{ ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      harness = pkgs.buildGoModule {
        pname = "harness";
        version = "0.1.0";
        src = ./..;
        vendorHash = "sha256-HyCjKbzrTC+kCMkmXvwhNWWaiBIz8CAvQiYGVa363o0=";
        subPackages = [ "cmd/harness" ];

        nativeBuildInputs = [
          pkgs.pkg-config
          pkgs.wrapGAppsHook4
        ];
        buildInputs = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
          pkgs.gtk4
          pkgs.webkitgtk_6_0
        ];

        meta = {
          description = "A minimal Wails v3 desktop app with an htmx frontend";
          homepage = "https://github.com/dmipeck/harness";
          license = pkgs.lib.licenses.mit;
          mainProgram = "harness";
          platforms = pkgs.lib.platforms.unix;
        };
      };
    in
    {
      packages = {
        default = harness;
        inherit harness;
      };

      # `nix flake check` builds the app package.
      checks.harness = harness;
    };
}
