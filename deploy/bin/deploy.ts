#!/usr/bin/env node
import * as cdk from 'aws-cdk-lib/core';
import { BackupStack } from '../lib/backup-stack';

const app = new cdk.App();
new BackupStack(app, 'JppS3Backup', {
  description: 'S3 bucket and IAM user for jpp-s3-backup (restic)',
  // The account comes from the credentials used to deploy; the region is fixed.
  env: { account: process.env.CDK_DEFAULT_ACCOUNT, region: 'us-east-1' },
});
