import * as cdk from 'aws-cdk-lib/core';
import { Match, Template } from 'aws-cdk-lib/assertions';
import { BackupStack, BUCKET_NAME, USER_NAME } from '../lib/backup-stack';

function synth(): Template {
  const app = new cdk.App();
  const stack = new BackupStack(app, 'TestStack', { env: { region: 'us-east-1' } });
  return Template.fromStack(stack);
}

/** Every statement of every IAM policy in the template. */
function policyStatements(template: Template): any[] {
  return Object.values(template.findResources('AWS::IAM::Policy')).flatMap(
    (policy: any) => policy.Properties.PolicyDocument.Statement,
  );
}

test('creates only the bucket, its policy, the user and the user policy', () => {
  const types = Object.values(synth().toJSON().Resources).map((r: any) => r.Type);
  expect(types.sort()).toEqual([
    'AWS::IAM::Policy',
    'AWS::IAM::User',
    'AWS::S3::Bucket',
    'AWS::S3::BucketPolicy',
  ]);
});

test('bucket is private, encrypted, versioned and retained', () => {
  const template = synth();
  template.hasResource('AWS::S3::Bucket', {
    DeletionPolicy: 'Retain',
    UpdateReplacePolicy: 'Retain',
    Properties: {
      BucketName: BUCKET_NAME,
      VersioningConfiguration: { Status: 'Enabled' },
      PublicAccessBlockConfiguration: {
        BlockPublicAcls: true,
        BlockPublicPolicy: true,
        IgnorePublicAcls: true,
        RestrictPublicBuckets: true,
      },
      OwnershipControls: { Rules: [{ ObjectOwnership: 'BucketOwnerEnforced' }] },
      BucketEncryption: {
        ServerSideEncryptionConfiguration: [
          { ServerSideEncryptionByDefault: { SSEAlgorithm: 'AES256' } },
        ],
      },
    },
  });
});

test('deleted data is kept for 30 days, then removed', () => {
  synth().hasResourceProperties('AWS::S3::Bucket', {
    LifecycleConfiguration: {
      Rules: [
        {
          Id: 'expire-deleted-data',
          Status: 'Enabled',
          NoncurrentVersionExpiration: { NoncurrentDays: 30 },
          ExpiredObjectDeleteMarker: true,
        },
        {
          Id: 'abort-incomplete-uploads',
          Status: 'Enabled',
          AbortIncompleteMultipartUpload: { DaysAfterInitiation: 7 },
        },
      ],
    },
  });
});

test('bucket policy only denies requests that do not use TLS', () => {
  const policies = Object.values(synth().findResources('AWS::S3::BucketPolicy'));
  expect(policies).toHaveLength(1);
  const statements = (policies[0] as any).Properties.PolicyDocument.Statement;
  expect(statements).toHaveLength(1);
  expect(statements[0]).toMatchObject({
    Effect: 'Deny',
    Action: 's3:*',
    Principal: { AWS: '*' },
    Condition: { Bool: { 'aws:SecureTransport': 'false' } },
  });
});

test('user has the fixed name and no access key, groups or managed policies', () => {
  const template = synth();
  template.resourceCountIs('AWS::IAM::AccessKey', 0);
  template.hasResourceProperties('AWS::IAM::User', {
    UserName: USER_NAME,
    Groups: Match.absent(),
    ManagedPolicyArns: Match.absent(),
    Policies: Match.absent(),
    LoginProfile: Match.absent(),
  });
});

test('user policy grants exactly what restic needs, on this bucket only', () => {
  const template = synth();
  const bucketId = Object.keys(template.findResources('AWS::S3::Bucket'))[0];
  const userId = Object.keys(template.findResources('AWS::IAM::User'))[0];
  const bucketArn = { 'Fn::GetAtt': [bucketId, 'Arn'] };

  template.resourceCountIs('AWS::IAM::Policy', 1);
  template.hasResourceProperties('AWS::IAM::Policy', { Users: [{ Ref: userId }] });

  // CDK may reorder actions depending on feature flags, so compare them sorted.
  const statements = policyStatements(template).map((s: any) => ({
    ...s,
    Action: [...s.Action].sort(),
  }));
  expect(statements).toEqual([
    {
      Sid: 'ListRepository',
      Effect: 'Allow',
      Action: ['s3:GetBucketLocation', 's3:ListBucket'],
      Resource: bucketArn,
    },
    {
      Sid: 'ReadWriteRepositoryObjects',
      Effect: 'Allow',
      Action: ['s3:DeleteObject', 's3:GetObject', 's3:PutObject'],
      Resource: { 'Fn::Join': ['', [bucketArn, '/*']] },
    },
  ]);
});

test('user cannot delete object versions or change the bucket', () => {
  const actions = policyStatements(synth()).flatMap((s: any) => s.Action);
  expect(actions.sort()).toEqual([
    's3:DeleteObject',
    's3:GetBucketLocation',
    's3:GetObject',
    's3:ListBucket',
    's3:PutObject',
  ]);
  expect(actions.some((a: string) => a.includes('*'))).toBe(false);
});
