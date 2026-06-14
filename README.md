# cpauthmanager

TUI for the CivicPlus Account Service API (`account-qa.civicplus.com`).

## Setup

```bash
go mod tidy
go build -o cpauthmanager .
./cpauthmanager
```

## First run

On first launch (or if no config exists) you'll see the **Configuration** screen.
Enter your OAuth2 client credentials — they're saved to `~/.config/cpauthmanager/config.json`.

| Field         | Default                                               |
|---------------|-------------------------------------------------------|
| Client ID     | *(your client ID)*                                    |
| Client Secret | *(your client secret)*                                |
| Base URL      | `https://account-qa.civicplus.com`                   |
| Auth URL      | `https://cpauthentication-qa.civicplus.com/connect/token` |
| Scope         | `account.api`                                         |

## Navigation

| Key           | Action                |
|---------------|-----------------------|
| `↑↓` / `jk`  | Move selection        |
| `Enter`       | Select / confirm      |
| `Tab`         | Next form field       |
| `n`           | New item (list views) |
| `d`           | Delete selected item  |
| `e`           | Edit (User Info)      |
| `q` / `Esc`   | Back / cancel         |
| `Ctrl+C`      | Quit                  |

## Features

- **Personal Access Tokens** — list, create (with description, expiry, scopes), revoke
- **User Info** — view and edit current user (name, DOB)
- **Phone Numbers** — list, add, delete
- **Physical Addresses** — list, add, delete
- **Agreements** — read-only list
- **Account History** — read-only audit log

Config is stored at `~/.config/cpauthmanager/config.json` (mode 0600).
