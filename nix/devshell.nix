{ ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      # nixpkgs still ships wails3 3.0.0-beta.3; the app pins v3.1.0.
      wails3 = pkgs.buildGoModule (finalAttrs: {
        pname = "wails3";
        version = "3.1.0";

        __structuredAttrs = true;

        src = pkgs.fetchFromGitHub {
          owner = "wailsapp";
          repo = "wails";
          tag = "v${finalAttrs.version}";
          hash = "sha256-Eqi2QEOdgjeJXYRtFJSYgqovDXn8PFoF5QExwhFg/+8=";
        };

        sourceRoot = "source/v3";
        vendorHash = "sha256-VmWjstXfAcbNf/3XpP6pUPbq5K3EApSCANFVzKsruVE=";
        subPackages = [ "cmd/wails3" ];

        preCheck = ''
          export HOME=$(mktemp -d)
        '';

        nativeBuildInputs = [ pkgs.pkg-config ];
        buildInputs = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [ pkgs.webkitgtk_6_0 ];

        meta = {
          description = "Build desktop applications using Go & Web Technologies, v3";
          homepage = "https://wails.io";
          license = pkgs.lib.licenses.mit;
          mainProgram = "wails3";
          platforms = pkgs.lib.platforms.unix;
        };
      });
    in
    {
      devShells.default = pkgs.mkShell {
        packages = [
          pkgs.go_1_26
          wails3
          pkgs.pkg-config
          pkgs.gtk4
          pkgs.webkitgtk_6_0
          pkgs.gh
          pkgs.nodejs
          pkgs.chromium
        ];
      };
    };
}
