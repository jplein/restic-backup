# S3 billing for the home directory backup

Estimated costs of backing up `$HOME` to S3 with restic, in us-east-1.
Prices are from AWS's public price list published 2026-11-29; see
[Sources](#sources) for what was and was not verified.

## Summary

| | Standard | Standard-IA |
|---|---|---|
| Storage for 1289 GB | $29.64/month | $16.11/month |
| Incremental backup run | cents | cents |
| Full restore to the Mac | about $107 | about $120 |

- Storage is the recurring cost. Standard-IA cuts it by about $13.50 a month.
- A restore is dominated by the data transfer charge ($0.09/GB), which is the
  same in every storage class.
- Standard-IA adds about $13 to a full restore, so it comes out ahead unless a
  full restore happens more than once a month. Time Machine is the easy restore
  path here, so S3 restores should be rare.
- In restic the class is set with `-o s3.storage-class=STANDARD_IA`. It only
  applies to objects uploaded with the option set.

## The storage estimate

```
$ du -skH $HOME
1351270208    /Users/jplein
```

- `du -k` reports KiB, so this is 1,351,270,208 / 1,048,576 = 1288.67 GiB.
- S3's "GB" is 2^30 bytes, so no unit conversion is needed.
- 1288.67 x $0.023 = $29.64/month on Standard.
- 1288.67 x $0.0125 = $16.11/month on Standard-IA.

## Why the real storage bill will differ

**`du` size is not repository size.** It is probably an overestimate, but it can
be off in either direction:

- Lower: restic deduplicates and compresses, and excluding caches,
  `node_modules`, the Trash and VM or Docker disk images can cut a lot.
- Higher: iCloud Drive or Photos files that are "optimized" (not downloaded)
  count as zero in `du`, but restic reading them will download and back them up.
- Undercounted: without Full Disk Access, `du` skips protected directories such
  as `~/Library/Mail`, and the errors go to stderr.

**The repository grows.** Every snapshot adds the changed data, and nothing
shrinks until `forget` and `prune` run. Large files that change often (VM
images, databases) add up quickly.

**The rate depends on region and class.** $0.023 is S3 Standard in us-east-1.

## What a backup run costs

A backup never downloads previously backed-up file contents, so incremental runs
cost cents in request fees and almost nothing in data transfer.

- From S3, restic reads only metadata: the config and key, the index files, the
  snapshot files, and the parent snapshot's directory trees. Most of this comes
  from the local cache in `~/Library/Caches/restic`.
- From disk, it checks every file's metadata and reads the contents of new or
  changed files only. It uploads only chunks that are not already in the index.
- If there is no parent snapshot (changed paths, or `--force`), restic re-reads
  every local file but still uploads nothing that is already stored.
- If the local cache is lost, restic re-downloads all index and tree data. That
  is typically well under 1% of the repository size.

The initial upload is about 82,500 PUT requests at restic's default 16 MiB pack
size: about $0.41 on Standard, $0.82 on Standard-IA.

## What a restore costs

Two separate charges apply to downloading:

1. **Retrieval fee**, per GB, depending on storage class. This is what the
   "Requests & data retrievals" table on the pricing page covers.
2. **Data transfer out to the internet**, listed under "Data transfer" on the
   same page. It applies to every class: $0.09/GB for the first 10 TB a month,
   after 100 GB free.

For a full restore of 1289 GB:

| Class | Retrieval fee | Data transfer out | Total |
|---|---|---|---|
| Standard | none | $107 | about $107 |
| Intelligent-Tiering | none | $107 | about $107 |
| Standard-IA | $13 | $107 | about $120 |
| Glacier Instant Retrieval | $39 | $107 | about $146 |

GET request fees add less than a dollar in every class.

The same charges apply to anything else that downloads data:
`restic check --read-data` downloads everything, and `prune` downloads the packs
it repacks.

Note on the pricing page: the "Infrequent Access Tier" row that shows n/a in
every column is most likely the sub-row under S3 Intelligent-Tiering. "S3
Standard - Infrequent Access" is a separate row with a $0.01/GB retrieval fee.

## Storage classes compared

All rates are us-east-1.

| | Standard | Standard-IA | Intelligent-Tiering | Glacier Instant Retrieval |
|---|---|---|---|---|
| Storage per GB-month | $0.023 | $0.0125 | $0.023, or $0.0125 in its Infrequent Access tier | $0.004 |
| Storage for 1289 GB | $29.64 | $16.11 | $29.64 or $16.11 | $5.15 |
| Retrieval per GB | none | $0.01 | none | $0.03 |
| PUT per 1,000 | $0.005 | $0.01 | $0.005 | $0.02 |
| GET per 1,000 | $0.0004 | $0.001 | $0.0004 | $0.01 |
| Minimum storage duration | none | 30 days | none listed | 90 days |
| Other | | small objects billed at a minimum size | $0.0025 per 1,000 objects a month for monitoring | small objects billed at a minimum size |

Intelligent-Tiering moves an object to its Infrequent Access tier only after 30
days without access, so data is billed at the Standard rate until then. The
monitoring fee is about $0.21 a month for 82,500 packs.

## Standard-IA caveats

None of these change the conclusion.

- **30-day minimum storage.** Data deleted sooner is billed for the full 30
  days, so pruning saves nothing until day 30.
- **Retrieval fee on maintenance reads.** `check --read-data` and `prune`
  repacking pay $0.01/GB on top of data transfer.
- **Higher request prices.** Still under a dollar for the initial upload.
- **Minimum billable object size (128 KB).** Restic's small files (snapshots,
  locks, keys) are each billed as 128 KB, which is fractions of a cent.

## Sources

Verified against the AWS price list for us-east-1, published 2026-11-29
(`https://pricing.us-east-1.amazonaws.com/offers/v1.0/aws/AmazonS3/current/us-east-1/index.json`
and the matching `AWSDataTransfer` file):

- All storage, request and retrieval rates in the tables above.
- Data transfer out at $0.09/GB for the first 10 TB, with 100 GB free a month.
- The 30-day and 90-day early-deletion charges.
- The Intelligent-Tiering monitoring fee, and that it has no retrieval fee.

Verified locally: `s3.storage-class` is listed by `restic options` in restic
0.19.1.

Not verified, stated from memory:

- S3 bills a "GB" as 2^30 bytes.
- The 128 KB threshold for the minimum billable object size. The price list
  confirms a small-object charge exists but does not state the threshold.
- Intelligent-Tiering's 30-day rule for moving objects to its Infrequent Access
  tier.
- Restic's default 16 MiB pack size, and the description of what a backup run
  reads. Neither was tested in this project.
- Which row on the pricing page shows n/a. The table is rendered by JavaScript
  and could not be read directly.
