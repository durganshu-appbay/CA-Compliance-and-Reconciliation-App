# Uploaded documents: where they are kept

Files uploaded on a company's Documents tab are kept in a folder on the server's computer,
set by `CA_DOCUMENTS_DIR`. The database holds only what is known about each file (document,
period, original name, type, size, SHA-256, who uploaded or removed it and when), never the
contents.

**During development, files are stored unencrypted.** Plan 1.7 asks for an encrypted folder
(offline) or a cloud bucket (web). All reading and writing goes through the `Store` interface in
`internal/documents/store.go`, so encryption or a bucket can be added there without changing the
API or the screens. Add encryption before any real client files are uploaded.

## Rules

- `CA_DOCUMENTS_DIR` must be an absolute path. The server refuses to start without it.
- Put it outside the repository and outside any folder a web server publishes. The app serves
  files only through `/api/.../document-files/{id}/content`, after checking the user's firm.
- Only the account that runs the server should be able to open it (see below).
- Files are named `firm-<id>/company-<id>/<random 32 hex characters>`. The original name is kept
  only in the database. Files are never deleted: Replace and Remove only mark the old record.
- Back the folder up together with the database; one without the other is incomplete.

## Windows: development (server run from PowerShell)

The server runs as your own user. A folder under your profile is a good place; for example, in
`%USERPROFILE%\.ca-compliance-dev\env.ps1`:

```powershell
$env:CA_DOCUMENTS_DIR = "$env:USERPROFILE\.ca-compliance-dev\documents"
```

Create it and allow only your own account:

```powershell
$dir = "$env:USERPROFILE\.ca-compliance-dev\documents"
New-Item -ItemType Directory -Force $dir | Out-Null
icacls $dir /inheritance:r /grant:r "$($env:USERDOMAIN)\$($env:USERNAME):(OI)(CI)F" /remove:g "NT AUTHORITY\SYSTEM" "BUILTIN\Administrators"
icacls $dir   # check: only your account is listed
```

`/inheritance:r` drops the permissions copied from the parent folder; `/grant:r` gives your
account full control, passed on to files and subfolders (`(OI)(CI)`). Windows often gives a new
folder its own entries for SYSTEM and Administrators as well, which `/inheritance:r` does not
touch; `/remove:g` takes them off. (Checked on the development PC.)

## Windows: as a service

`bin\server.exe service install` copies the shell's `CA_*` settings into the service, which runs
as the LocalSystem account (`SYSTEM`). Use a folder outside user profiles, and allow only `SYSTEM`:

```powershell
$dir = "C:\ProgramData\CA Compliance\documents"
New-Item -ItemType Directory -Force $dir | Out-Null
icacls $dir /inheritance:r /grant:r "SYSTEM:(OI)(CI)F" /remove:g "BUILTIN\Administrators" "$($env:USERDOMAIN)\$($env:USERNAME)"
icacls $dir   # check: only NT AUTHORITY\SYSTEM is listed
$env:CA_DOCUMENTS_DIR = $dir   # then run: bin\server.exe service install
```

This was not yet tried as a service (installing one is still open). Administrators can still take
ownership of the folder; Windows does not allow shutting them out completely. A backup job must
run as `SYSTEM`, or be given read access with another `/grant`.

## Linux (web mode, container)

The server creates the folder with mode `0700` if it does not exist. If you create it yourself,
make it owned by the user the server runs as and readable only by it:

```sh
install -d -m 0700 -o caserver -g caserver /var/lib/ca-compliance/documents
```

## Tests

Go tests and the Playwright test server (`tools/e2eserver`) use throwaway folders that are
removed afterwards. Use invented files only.
