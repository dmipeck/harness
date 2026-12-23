{ ... }:
{
  perSystem =
    { pkgs, ... }:
    let
      frontend = pkgs.buildNpmPackage {
        pname = "harness-frontend";
        version = "0.1.0";
        src = ../cmd/harness/frontend;
        npmDepsHash = "sha256-B4pCziRR2rLiIjLWIwiVnkJWV+AXpME0e3Icrmg47og=";
        npmBuildScript = "build";
        installPhase = ''
          runHook preInstall
          mkdir -p $out
          cp -r dist/. $out/
          runHook postInstall
        '';
      };

      harness = pkgs.buildGoModule {
        pname = "harness";
        version = "0.1.0";
        src = ./..;
        vendorHash = "sha256-HyCjKbzrTC+kCMkmXvwhNWWaiBIz8CAvQiYGVa363o0=";
        subPackages = [ "cmd/harness" ];

        preBuild = ''
          mkdir -p cmd/harness/frontend/dist
          cp -r ${frontend}/. cmd/harness/frontend/dist/
        '';

        nativeBuildInputs = [
          pkgs.pkg-config
          pkgs.wrapGAppsHook4
        ];
        buildInputs = pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
          pkgs.gtk4
          pkgs.webkitgtk_6_0
        ];

        meta = {
          description = "A Wails v3 chat window with a Vue frontend";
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
        inherit harness frontend;
      };

      # `nix flake check` builds the app package.
      checks.harness = harness;
    };
}
