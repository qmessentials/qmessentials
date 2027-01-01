---
title: Void a sample
description: Withdraw all of a sample's results after an input error.
---

Void a sample when input errors mean its results should not be used. Voiding
applies to the whole sample; you cannot void a single result.

:::caution
Voiding cannot be undone. A voided sample cannot accept results or be reopened.
:::

## Before you start

- You need the **Quality Manager** role.
- You must not have submitted any of the sample's results. If you have, another
  Quality Manager must void it.
- The sample's status must be **TESTING**. If it is **COMPLETED**, first change
  its status to **TESTING** and choose **Update status**. An **ARCHIVED** sample
  cannot be voided.

## Void the sample

1. Open **Samples** and choose the serial number.
2. Under **Void sample**, select a reason: **ENTRY ERROR** or **OTHER**.
3. Add a comment if it will help someone understand what happened. This is
   optional.
4. Choose **Void sample**, then confirm.

The sample's status changes to **INVALIDATED**. Its page shows the reason, who
voided it, when, and any comment. Its results are no longer shown or used. They
are not deleted or changed.

## If the sample cannot be voided

- **You submitted a result for this sample.** Ask another Quality Manager.
- **A result has no recorded submitter.** QMEssentials cannot show that you did
  not enter it, so the sample cannot be voided.
- **The sample failed its integrity check.** Its stored details have changed
  outside QMEssentials or its digest is missing. Ask your IT team to
  investigate.
