---
name: flexsearch
description: Write (and optionally run) a FlexibleSearch query against a HAC environment
argument-hint: <task description> [-p project] [-e env]
---
Write a FlexibleSearch query for the task the user describes.

Rules:
- Use {TypeName} for item types, {field} for attributes
- Use the :o suffix for optional (outer) joins / localized attributes: {name[en]:o}
- Use `!` for exact type without subtypes: {Product!}
- Types follow the SAP Commerce type system (GenericItem, Product, Category, Order, CronJob, ...)
- Escape single quotes in literals by doubling them: 'o''brien'
- Prefer ORDER BY on indexed fields; always keep the result bounded (use --max-count)
- For raw SQL use the --sql flag (table names like `products`, columns like `p_code`)
- For a plain count prefer `hac count <Type> --where "..."`
- For cron jobs (status, last run, triggers, next run) prefer `hac cronjobs -c|-j|-b <code> [--like]`

Provide:
1. The FlexibleSearch query
2. A brief explanation of what it does
3. The command: `./bin/hac flexsearch -p <project> -e <env> "<query>" [-f csv|json] [-o file] [--max-count N]`
   (subcommand first: the permission rules of the agents match on `./bin/hac <subcommand>`)

If the user gave a project/environment (or asked to run it), build with `make build` if `bin/hac` is missing,
run the query and summarise the result. FlexibleSearch is read-only, so running it needs no extra confirmation.
