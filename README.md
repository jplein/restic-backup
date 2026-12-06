# jpp-s3-backup

Backs up a Mac to an S3 bucket with [restic](https://restic.net).

- `cmd/`, `internal/`: the `jpp-s3-backup` tool, written in Go. It runs restic
  with the right arguments; restic does the actual work.
- `deploy/`: a CDK project that creates the S3 bucket and the IAM user the
  tool runs as.
- `flake.nix`: pins Go, restic and Node. The built package has the pinned
  restic baked in, so it does not depend on `PATH`.

## One-time setup

1. **Dev shell.** Run `direnv allow` in the repo root.

2. **Create the bucket and IAM user.** With credentials that can administer
   the AWS account:

   ```sh
   cd deploy
   npm ci
   npx cdk bootstrap   # once per account and region
   npx cdk deploy
   ```

3. **Create the access key** for the backup user and save both values in
   1Password. The key is not created by the stack, so the secret never appears
   in CloudFormation.

   ```sh
   aws iam create-access-key --user-name jpp-s3-backup
   ```

4. **Choose a repository password** and save it in 1Password too. Without it
   the backup cannot be read.

5. **Install the tool.**

   ```sh
   nix profile add .
   ```

6. **Write the config.**

   ```sh
   mkdir -p ~/.config/jpp-s3-backup
   cp config.example.toml ~/.config/jpp-s3-backup/config.toml
   ```

7. **Create the repository.**

   ```sh
   jpp-s3-backup init
   ```

## Secrets

The tool stores no secrets. It reads them from the environment and passes
them to restic unchanged:

| Variable | Purpose |
| --- | --- |
| `RESTIC_PASSWORD` | Repository password. Required. |
| `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | The backup user's access key. `AWS_PROFILE` also works. |

With 1Password (adjust the `op://` references to where you saved the items):

```sh
RESTIC_PASSWORD="$(op read 'op://Private/jpp-s3-backup/password')" \
AWS_ACCESS_KEY_ID="$(op read 'op://Private/jpp-s3-backup/access key id')" \
AWS_SECRET_ACCESS_KEY="$(op read 'op://Private/jpp-s3-backup/secret access key')" \
jpp-s3-backup backup
```

## Commands

```sh
jpp-s3-backup init
jpp-s3-backup backup
jpp-s3-backup restore --src <path relative to root> --dest <directory> [--snapshot <id>]
```

- `init` creates the restic repository if the bucket does not hold one yet,
  and does nothing otherwise. The bucket itself must already exist.
- `backup` backs up `root` from the config, then applies the `[retention]`
  policy if there is one.
- `restore` puts the contents of a directory directly into `--dest`, and a
  single file at `<dest>/<file name>`. Use `--src .` for everything. It
  restores from the latest snapshot unless `--snapshot` is given, and
  overwrites existing files in `--dest`.

The exit status is restic's. Status 3 from `backup` means a snapshot was
saved but some files could not be read; the retention policy is skipped in
that case, so nothing is deleted after an incomplete backup.

For anything else, run restic directly with the same environment:

```sh
restic -r s3:s3.us-east-1.amazonaws.com/jpp-s3-backup snapshots
```

## What gets backed up

restic excludes nothing by default. Everything under `root` is backed up
except what the `exclude` list in the config names.

- **Photos.** The Photos library is included, but only what is on disk. For
  full-size originals, set Photos → Settings → iCloud → "Download Originals to
  this Mac".
- **Protected folders.** macOS blocks access to some folders (Photos, Mail,
  Messages, Safari) unless the terminal app has Full Disk Access under System
  Settings → Privacy & Security. Files that cannot be read show up as errors
  and exit status 3.
- **iCloud Drive.** Reading an online-only file makes macOS download it.

## Deleted data

The bucket is versioned, and the backup user cannot delete object versions.
Anything it deletes or overwrites, including data removed by the retention
policy, stays recoverable as a noncurrent version for 30 days and is then
removed by a lifecycle rule. Recovering it needs credentials other than the
backup user's.

## Development

```sh
go test ./...        # includes tests that run restic against a local repository
nix build            # builds ./result/bin/jpp-s3-backup and runs the tests

cd deploy
npm test             # checks the bucket settings and the IAM policy
npx cdk synth        # prints the CloudFormation template
```

After changing Go dependencies, update `vendorHash` in `flake.nix` as its
comment describes.
