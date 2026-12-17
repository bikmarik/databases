# Lending Desk

Lending Desk tracks equipment, borrowers, and returns for a local DSBA
Databases course demo. Go serves the TypeScript interface and stores loan
history in PostgreSQL 18.

## Run with Docker

You need Git and a running Docker engine with Docker Compose. Use Linux
containers if you run Docker Desktop on Windows.
[Install Docker Compose](https://docs.docker.com/compose/install/).

1. Clone the repository and enter the project directory.

    ```sh
    git clone https://github.com/bikmarik/databases.git
    cd databases
    ```

2. Build and start the app and PostgreSQL 18.7.

    ```sh
    docker compose up --build -d --wait
    ```

3. Open [Lending Desk](http://127.0.0.1:8080). The dashboard shows how many
   items are available, how many loans are open or overdue, and how many
   members are borrowing equipment. Overdue loans count toward the open total.
   Select **Inventory**, **Loans**, or **Members** to open the full register.
   Click **Dashboard** or the Lending Desk logo to return home.

   New databases start empty. Restarting the app preserves your records.

The app listens on your machine's loopback interface. The PostgreSQL container
uses a Unix socket shared with the app.

Lending Desk has no sign-in. Anyone who can reach its port can read, change,
and replace every record. Keep the published port bound to `127.0.0.1` in
`compose.yaml`; don't publish it on all interfaces or a shared network.

### Set the time zone

PostgreSQL decides today's date, which loans are overdue, and the checkout and
return dates. The containers run in UTC, so outside UTC the desk can show
yesterday's or tomorrow's date for part of the day. To use your own zone, add
its [IANA name](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones)
to an `.env` file in the project directory and restart the app.

```sh
LENDING_TIMEZONE=Europe/Moscow
```

The app refuses to start if PostgreSQL doesn't recognize the zone. Without
Docker, set `LENDING_TIMEZONE` in the environment before `go run .`. Don't
use `PGTZ` for this: the Go driver reads it but never sends it to the server.

## Generate a sample dataset

Click **Generate dataset** at the bottom of any screen. The app picks one
of [10 themes](samples.go) at random. PostgreSQL creates six items, three
members, and three loans in one transaction. Each run pairs borrowers and
equipment at random and includes a current loan, an overdue loan, and a
return. Generated records stay in your local database.

If any records exist, the app asks before replacing them. Cancel to keep
your data. Confirming replaces all three tables, including manual edits.
The next selection in the same browser tab skips the last theme.

## Load a ready-made dataset

The [10 sample SQL files](db/samples/) let you choose a specific theme
instead of generating random records. Each file uses fixed equipment and
borrowers, with loan dates relative to the day you load it.

Start the app with empty tables. To load the library dataset, run these
commands from the project directory and refresh your browser.

```sh
docker compose cp db/samples/library.sql db:/tmp/sample.sql
docker compose exec db psql -X -U lendingdesk -d lendingdesk -1 -v ON_ERROR_STOP=1 -f /tmp/sample.sql
```

Replace `library.sql` with another sample filename to use a different theme.
Docker never imports these files automatically.

## Check out and return equipment

Generate a dataset or add an item and a member to the empty desk first.

1. In **Inventory**, find an available item and click **Check out**.
2. Select a member, set a due date, and click **Check out**.
3. In **Loans**, find the loan, click **Return**, then click **Confirm return**.

Use **Members** to add and edit borrowers, and **Inventory** to add and edit
equipment. To delete a record, use the button in its edit dialog. PostgreSQL
prevents two open loans for the same item and protects equipment and members
referenced by loan history.

## Database schema

The homepage shows the database diagram below the three navigation buttons.
It lists each table's columns and marks primary and foreign keys.

```mermaid
erDiagram
    equipment ||--o{ loans : "appears in"
    members ||--o{ loans : "take out"
    equipment {
        bigint id PK
        text name
        text category
        text tag
    }
    loans {
        bigint id PK
        bigint equipment_id FK
        bigint member_id FK
        date checked_out_on
        date due_on
        date returned_on "nullable"
    }
    members {
        bigint id PK
        text name
        text email
    }
```

Each loan references one item and one member. An item can have many loans
over time. A partial unique index on `loans.equipment_id` allows only one
loan per item where `returned_on` is null. Text columns must be trimmed and
fit on one line, which also applies to SQL you run by hand.

- [Schema](db/schema.sql) defines the tables, keys, constraints, and indexes.
- [Generator](db/generate.sql) creates the records from parameters supplied
  by the app. Use `go run . -demo` to generate data when initializing a new
  database without Docker.
- [Demo records](db/demo.sql) load the original equipment lending example
  into empty tables with dates relative to today.
- [Snapshot](db/snapshot.sql) restores the original schema and records with
  their fixed dates. See [Restore the snapshot](#restore-the-snapshot).

### Schema versions

The app records its schema version in the `lendingdesk_schema` table and
upgrades older databases when it starts. Version 2 replaced the version 1
text checks, which allowed leading and trailing spaces and line breaks.
Existing rows are not rechecked, but editing one of them requires values
that pass the new checks. After an upgrade, older builds of the app refuse
to start on that database.

### Restore the snapshot

The snapshot needs an empty database, so load it before the app first
starts. With Docker, this removes the data volume and **deletes all your
records**.

```sh
docker compose down -v
docker compose up -d --wait db
docker compose cp db/snapshot.sql db:/tmp/snapshot.sql
docker compose exec db psql -X -U lendingdesk -d lendingdesk -v ON_ERROR_STOP=1 -f /tmp/snapshot.sql
docker compose up -d --wait
```

The snapshot creates schema version 1, and the app upgrades it to the current
version when it starts.

## Stop and restart the app

From the project directory, stop the containers and keep the data volume.

```sh
docker compose down
```

Start the containers again with your saved records.

```sh
docker compose up -d --wait
```

## Troubleshoot Docker

- If you use Colima on macOS, run `colima start` before using Compose.
- If port 8080 is in use, add `LENDING_PORT=8081` to an `.env` file in the
  project directory. Run `docker compose up -d --wait` and open
  [Lending Desk on port 8081](http://127.0.0.1:8081).
- If the app fails to start, check container status with `docker compose ps`
  and read the startup logs with `docker compose logs app db`.
- To inspect the running database, start a PostgreSQL shell with
  `docker compose exec db psql -U lendingdesk -d lendingdesk`.

## Develop without Docker

These commands use Go 1.25 or newer, Node.js 24 with npm, and PostgreSQL 18
with local Unix socket authentication. The example uses `/tmp` for the
socket. On Linux, replace `/tmp` with the server's socket directory, commonly
`/var/run/postgresql`.

1. From the project directory, build the interface.

    ```sh
    npm ci
    npm run build
    ```

2. Set the connection URL and create an empty database.

    ```sh
    export DATABASE_URL='postgresql:///lendingdesk?host=/tmp&sslmode=disable'
    createdb --host=/tmp lendingdesk
    ```

    If you already have a Lending Desk database, set the connection URL and
    skip the database creation command.

3. Start the server and open [Lending Desk](http://127.0.0.1:8080).

    ```sh
    go run .
    ```

After editing the [TypeScript interface](web/desk.ts), run `npm run build` and
restart the Go server. Go embeds the generated JavaScript and other web assets.

### Run tests

Build the interface first. Set `DATABASE_URL` to a test database where your
role can create schemas. Each PostgreSQL integration test creates and removes
its own schema. Install a C toolchain for the race detector.

```sh
TEST_DATABASE_URL="$DATABASE_URL" go test -race -v ./...
```

Without `TEST_DATABASE_URL`, the PostgreSQL tests are skipped and only the
HTTP tests run. Set `REQUIRE_TEST_DB=1` to make them fail instead.

GitHub Actions runs the same tests against PostgreSQL 18.7 on every pull
request and every push to the default branch, with `REQUIRE_TEST_DB=1`. It also builds the
Docker images, starts them with Compose and checks that the app serves a
generated dataset. See [the workflow](.github/workflows/ci.yml).

## Get help

Report setup problems or bugs in
[GitHub Issues](https://github.com/bikmarik/databases/issues).
