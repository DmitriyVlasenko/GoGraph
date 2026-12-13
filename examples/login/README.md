# Login architecture demo

From the repository root, run

```sh
go run ./cmd/gograph serve --addr 127.0.0.1:7782 examples/login
```

Open [Architecture](http://127.0.0.1:7782/#architecture). The viewer reads
the two commands without starting them. `cmd/web` registers `POST /session`.
Its handler sends a POST to `/login`, which `cmd/login` registers.

Select the dashed link to see the call and registration side by side.
The method and path match uniquely within this module. The graph cannot
verify where production traffic goes. Double-click either service to see
its package, then expand it to see individual functions.

The login handler returns HTTP 204. This example has no credentials or
authentication logic.
