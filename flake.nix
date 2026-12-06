{
  description = "jpp-s3-backup: back up a Mac to S3 with restic";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "aarch64-darwin"
        "x86_64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      packages = forAllSystems (
        pkgs:
        let
          fs = pkgs.lib.fileset;
        in
        rec {
          jpp-s3-backup = pkgs.buildGoModule {
            pname = "jpp-s3-backup";
            version = "0.1.0";

            # Only what the Go build and tests read, so editing deploy/ or the
            # docs does not rebuild.
            src = fs.toSource {
              root = ./.;
              fileset = fs.unions [
                ./go.mod
                ./go.sum
                ./cmd
                ./internal
                ./config.example.toml
              ];
            };

            # Update after changing Go dependencies: set to pkgs.lib.fakeHash,
            # run `nix build`, and copy the hash from the error message.
            vendorHash = "sha256-n58Qmiv3gik1qkuXQFbQ+soeOQtUz1dUocEAJepqp/E=";

            # Bake in the pinned restic so the installed binary never depends on PATH.
            ldflags = [
              "-s"
              "-w"
              "-X main.resticPath=${pkgs.restic}/bin/restic"
            ];

            # The integration tests run the pinned restic against a local repository.
            nativeCheckInputs = [ pkgs.restic ];

            meta.mainProgram = "jpp-s3-backup";
          };
          default = jpp-s3-backup;
        }
      );

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.restic
            # For the CDK project in deploy/.
            pkgs.nodejs_24
          ];
        };
      });
    };
}
