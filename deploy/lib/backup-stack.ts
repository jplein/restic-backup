import * as cdk from 'aws-cdk-lib/core';
import * as iam from 'aws-cdk-lib/aws-iam';
import * as s3 from 'aws-cdk-lib/aws-s3';
import { Construct } from 'constructs';

export const BUCKET_NAME = 'jpp-s3-backup';
export const USER_NAME = 'jpp-s3-backup';

/** How long data deleted or overwritten by the backup user stays recoverable. */
export const DELETED_DATA_RETENTION_DAYS = 30;

/**
 * The S3 bucket holding the restic repository, and the IAM user that
 * jpp-s3-backup runs as.
 *
 * The user's access key is deliberately not created here, so that the secret
 * never appears in CloudFormation. Create it after deploying with:
 *
 *   aws iam create-access-key --user-name jpp-s3-backup
 */
export class BackupStack extends cdk.Stack {
  constructor(scope: Construct, id: string, props?: cdk.StackProps) {
    super(scope, id, props);

    const bucket = new s3.Bucket(this, 'Bucket', {
      bucketName: BUCKET_NAME,
      // The backups must outlive the stack.
      removalPolicy: cdk.RemovalPolicy.RETAIN,
      blockPublicAccess: s3.BlockPublicAccess.BLOCK_ALL,
      objectOwnership: s3.ObjectOwnership.BUCKET_OWNER_ENFORCED,
      encryption: s3.BucketEncryption.S3_MANAGED,
      enforceSSL: true,
      // The backup user can delete and overwrite objects, but not object
      // versions. With versioning on, whatever it removes is kept as a
      // noncurrent version until the lifecycle rule below expires it.
      versioned: true,
      lifecycleRules: [
        {
          id: 'expire-deleted-data',
          noncurrentVersionExpiration: cdk.Duration.days(DELETED_DATA_RETENTION_DAYS),
          expiredObjectDeleteMarker: true,
        },
        {
          id: 'abort-incomplete-uploads',
          abortIncompleteMultipartUploadAfter: cdk.Duration.days(7),
        },
      ],
    });

    const user = new iam.User(this, 'User', { userName: USER_NAME });

    // Exactly the permissions restic documents for an S3 repository. Written
    // out by hand because bucket.grantReadWrite() also grants s3:DeleteObject*,
    // which would let the user destroy noncurrent versions.
    new iam.Policy(this, 'ResticRepositoryPolicy', {
      policyName: 'restic-repository',
      users: [user],
      statements: [
        new iam.PolicyStatement({
          sid: 'ListRepository',
          actions: ['s3:ListBucket', 's3:GetBucketLocation'],
          resources: [bucket.bucketArn],
        }),
        new iam.PolicyStatement({
          sid: 'ReadWriteRepositoryObjects',
          actions: ['s3:GetObject', 's3:PutObject', 's3:DeleteObject'],
          resources: [bucket.arnForObjects('*')],
        }),
      ],
    });
  }
}
