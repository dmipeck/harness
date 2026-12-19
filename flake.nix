{
  description = "Harness — a Wails v3 desktop app with an htmx frontend";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f (import nixpkgs { inherit system; }));

      # nixpkgs still ships wails3 3.0.0-beta.3; the app pins v3.1.0.
      wails3For = pkgs: pkgs.buildGoModule (finalAttrs: {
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

      harnessFor = pkgs: pkgs.buildGoModule {
        pname = "harness";
        version = "0.1.0";
        src = ./.;
        vendorHash = "sha256-7MUD3K6i0+0TGSVeGT7dND1J2HthXkL06Q++PHCtXE0=";

        nativeBuildInputs = [ pkgs.pkg-config pkgs.wrapGAppsHook4 ];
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
    in {
      packages = forAllSystems (pkgs: {
        default = harnessFor pkgs;
        harness = harnessFor pkgs;
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go_1_26
            (wails3For pkgs)
            pkgs.pkg-config
            pkgs.gtk4
            pkgs.webkitgtk_6_0
          ];
        };
      });
    };
}
