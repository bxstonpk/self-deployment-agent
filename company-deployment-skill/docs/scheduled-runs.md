# Scheduled runs (DEC-036)

Use this when an employee wants their application to do something at set
times, for example "every midnight, pull the data from the other systems and
analyse it".

The application doesn't need a scheduler of its own. It sleeps between
requests (scale-to-zero), so a timer inside it wouldn't fire anyway. Instead,
the platform keeps the clock:

1. At the time, the platform starts the service, and its database, if they
   are asleep.
2. It calls the endpoint the schedule names, with a token only the
   platform and the application know.
3. It keeps the service awake until the endpoint answers or the timeout
   passes.
4. It records the outcome. If a run on the clock fails, the owners get a
   notification.

**Production runs on the clock. A dev copy never does.** On dev, run a
schedule on request (`run_schedule`) to try it. That is how to test it
before production.

## 1. Declare it in `deployment.yaml`

```yaml
schedules:
  - name: nightly-import      # lowercase letters, digits, dashes; unique
    cron: "0 0 * * *"         # minute hour day month weekday: every midnight
    timezone: Asia/Bangkok    # optional; Asia/Bangkok if left out
    service: api              # one of the services declared above
    method: POST              # optional; GET or POST, POST if left out
    path: /jobs/nightly-import  # the service's own path, no /<app>/api prefix
    timeout: 30m              # optional; 1m to 6h, 30m if left out
```

- Up to 10 schedules per application.
- A schedule may run at most every 5 minutes: `*/5 * * * *` is the most
  often.
- `@daily` and `@hourly` work. `@every` does not.
- Some useful crons:
  - `0 0 * * *`: every midnight;
  - `30 6 * * 1-5`: 06:30 on weekdays;
  - `0 */4 * * *`: every 4 hours;
  - `0 2 1 * *`: 02:00 on the 1st of each month.

Validation checks every field and names each problem. A schedule only takes
effect when the application is deployed: each deployment keeps the
schedules it was deployed with.

## 2. Write the endpoint, and check the token

Every application gets an environment variable, `PLATFORM_SCHEDULE_TOKEN`.
Each scheduled call sends it back in the header `X-Platform-Schedule-Token`.

The endpoint must refuse any call whose header doesn't match. Without this
check, anyone on the LAN could start the job through the application's
public address.

Two more headers come with each call, useful in logs:
- `X-Platform-Schedule`: the schedule's name;
- `X-Platform-Schedule-Run`: the run's id.

The endpoint should:
- **do the work, then answer.** The platform waits up to the timeout, so
  don't answer first and work on in the background: the service could be
  stopped as idle once the call ends.
- **answer 2xx when the work succeeded,** and anything else when it didn't.
  Only 2xx counts as success.
- **answer with a short text or JSON summary** (e.g. `{"imported": 1200}`).
  The first 1,000 characters are kept with the run, for the owner to see.
- **be safe to run twice.** A run cut off by a platform restart is
  recorded as failed, and the owner may run it again.

Python (Flask):

```python
import hmac, os
from flask import request, abort, jsonify

@app.post("/jobs/nightly-import")
def nightly_import():
    token = os.environ.get("PLATFORM_SCHEDULE_TOKEN", "")
    if not token or not hmac.compare_digest(request.headers.get("X-Platform-Schedule-Token", ""), token):
        abort(403)
    count = run_import()          # the actual work
    return jsonify(imported=count)
```

Node.js / TypeScript (Express):

```js
import crypto from 'node:crypto'

function fromPlatform(req) {
  const want = Buffer.from(process.env.PLATFORM_SCHEDULE_TOKEN || '')
  const got = Buffer.from(req.get('X-Platform-Schedule-Token') || '')
  return want.length > 0 && got.length === want.length && crypto.timingSafeEqual(got, want)
}

app.post('/jobs/nightly-import', async (req, res) => {
  if (!fromPlatform(req)) return res.status(403).end()
  const count = await runImport()
  res.json({ imported: count })
})
```

Go:

```go
mux.HandleFunc("POST /jobs/nightly-import", func(w http.ResponseWriter, r *http.Request) {
	want := os.Getenv("PLATFORM_SCHEDULE_TOKEN")
	got := r.Header.Get("X-Platform-Schedule-Token")
	if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	n, err := runImport(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]int{"imported": n})
})
```

If the work needs credentials for another system, have the owner add them
as secrets (Admin Portal → the application's **Secrets**). Never put them in
the source or `deployment.yaml`.

## 3. Try it on dev, then deploy to production

1. Deploy to dev as usual.
2. `run_schedule(dev_application_id, "nightly-import")` starts a run at
   once. `get_schedules(dev_application_id)` shows how it ended:
   - the status: `succeeded`, `failed` or `timed_out`;
   - the HTTP status;
   - the start of the answer, or the error.
3. Show the employee the result. Fix and repeat until it succeeds.
4. Deploy to production. `get_schedules(application_id)` then shows
   `next_run_at` for each schedule.

## What each run status means

| Status | Meaning |
|---|---|
| `running` | Called, and waiting for the answer. |
| `succeeded` | The endpoint answered 2xx. |
| `failed` | The service couldn't start, the endpoint answered something other than 2xx, the connection failed, or platform-api restarted mid-run (the application may still have finished). |
| `timed_out` | No answer within the schedule's timeout. Raise `timeout`, or make the job shorter. |
| `skipped` | The previous run of this schedule was still going when this one was due. Nothing was called. |

## Limits worth knowing

- **Times:**
  - If platform-api was down when a run was due, and is back within 10
    minutes, the latest missed run happens late.
  - Older missed runs, and runs due before the deployment, don't happen.
- **Concurrency:**
  - One run of a schedule at a time.
  - At most 3 runs, across all applications, call their applications at
    once. The others wait their turn.
- **Rollback:** a rollback takes the schedules in the current
  `deployment.yaml`, as it does the rest of the yaml.
- **Suspended or not running:** an application that isn't running has no
  runs on the clock.
