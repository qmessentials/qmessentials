---
title: Set up serial number parsing
description: Extract values such as a model or plant from a product's serial numbers.
---

A product can have a parser that reads named values from each sample's serial
number. Parsing is optional. Without a parser, any serial number is accepted and
no values are recorded.

:::caution
Once a product has a parser, samples whose serial numbers do not match it cannot
be registered.
:::

## Before you start

- You need the **Quality Manager** role.
- The product must already exist. You cannot add products on this page.
- You need to know regular expressions.

## Add a parser

1. Under **Configuration** on the home page, choose **Products**, then choose
   the part number.
2. Select **Parse serial numbers**.
3. Enter the **Regular expression**. Give each value you want to keep a named
   group.
4. Edit the **JSON Schema** to describe those values. The page starts with an
   example.
5. Under **Try a sample serial number**, enter a real serial number, then press
   Enter or leave the field. Check the values shown.
6. Choose **Save product**.

For serial numbers such as `KETST-000001-001`, this expression records `type`
as `KETST` and `model` as `000001`:

```text
(?<type>[A-Z]+)-(?<model>\d+)-\d+
```

```json
{
  "type": "object",
  "properties": {
    "type": {"type": "string"},
    "model": {"type": "string"}
  },
  "required": ["type", "model"]
}
```

## Rules for the regular expression

- It must match the whole serial number. You do not need `^` or `$`.
- It needs at least one named group, such as `(?<model>\d+)`.
- To group without recording a value, use `(?:...)`. Unnamed groups such as
  `(\d+)` are not accepted.
- Every named group must appear under `properties` in the schema.

## Rules for the schema

- A value's `type` can be `string`, `integer`, `number`, or `boolean`. Without a
  type, it is kept as text.
- Use `string` for codes with leading zeros. As an `integer`, `000001` becomes
  `1`.
- A `number` is written with digits and an optional decimal point, such as
  `12.5`. A `boolean` is `true` or `false`.
- Values listed under `required` must be present. To make a value optional,
  leave it out of that list.

## Change or remove a parser

Changes apply only to samples registered afterwards. Existing samples keep the
values recorded when they were registered. To stop parsing, clear
**Parse serial numbers** and choose **Save product**.
