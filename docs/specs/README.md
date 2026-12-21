# specs

Spec-driven development documents for zoorompt. Implementation starts only after
the documents are agreed.

| File | Purpose |
|---|---|
| `00-decisions.md` | Decision log: each open question, the options, what was chosen and why |
| `01-requirements.md` | Who uses it, what problem it solves, features and what "done" means for each |
| `02-design.md` | Components, run isolation, data model, events, data classification |
| `03-plan.md` | Implementation steps and how each is verified |
| `04-plugin-api.md` | Plugin manifest, permissions, JSON-RPC methods, diagnostic format |
| `inputs/` | The user's requirements as given, kept verbatim |

Decisions are made one at a time in conversation and recorded in `00-decisions.md`
as they are made. Later documents cite decision IDs (`D-01`, `D-02`, ...) instead
of restating them.
