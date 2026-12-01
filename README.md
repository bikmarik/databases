# Lending Desk

A local equipment lending prototype for the DSBA Databases group project. Go serves the browser GUI and stores equipment, members, and loan history in SQLite. The GUI is written in TypeScript.

## Run locally

Requires Go 1.25 or newer, CGO, a C compiler, and SQLite 3.35 or newer with development headers. On macOS, the Xcode Command Line Tools supply the compiler and SQLite SDK. The application has no Go module dependencies.

```sh
go run . -demo
```

Open [Lending Desk](http://127.0.0.1:8080) in your browser. The demo flag seeds only a newly initialized database. To start with an empty database or use a different local port:

```sh
go run . -db my-desk.sqlite -port 8081
```

## Use the desk

- **Inventory** lets you add, search, edit, and check out tagged equipment.
- **Members** lets you add and edit borrowers and inspect their open loan counts.
- **Loans** shows active, overdue, and returned records. Select **Return** to close an active loan and make its asset available again.
- **Delete** is available from the edit dialog. SQLite preserves loan history by blocking deletion of referenced members and assets.

The data stays in the SQLite file selected by `-db` (default `lending.sqlite`). The server accepts connections on loopback and has no user accounts.

## Edit the GUI

The Go build embeds the compiled `web/app.js` so running the app does not require Node. After changing `web/app.ts`, regenerate the embedded file with the TypeScript compiler and restart the Go process.

```sh
npx --yes --package typescript@6.0.3 tsc -p tsconfig.json
```

`schema.sql` defines the constraints. The partial unique index makes checkout atomic and prevents two open loans for the same asset, including concurrent requests. Returning equipment updates its open loan in one statement. The desk reads the three views within one read transaction.
