import { expect, test } from "bun:test";
import { decode, encode } from "cbor-x";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { WorkerResponse } from "../engine";

async function until(ready: () => boolean, message: string) {
  const deadline = Date.now() + 18000;
  while (!ready()) {
    if (Date.now() >= deadline) throw new Error(message);
    await Bun.sleep(10);
  }
}

function launch(script: string, env: Record<string, string>) {
  const args = script === "index.ts" ? ["--eval", `
    Bun.serve = new Proxy(Bun.serve, {
      apply(serve, self, [options]) {
        const server = serve.call(self, { ...options, port: 0, hostname: "127.0.0.1" });
        console.log("listening:" + server.port);
        return server;
      },
    });
    await import("./index.ts");
  `] : [script];
  return Bun.spawn([process.execPath, ...args], {
    cwd: join(import.meta.dir, ".."), env: { ...process.env, ...env },
    stdout: "pipe", stderr: "pipe",
  });
}

async function engineTest(run: (connect: (worker?: string) => Promise<WebSocket>) => Promise<void>) {
  const dir = mkdtempSync(join(tmpdir(), "inference-"));
  const child = launch("index.ts", { APPDATA: dir, WORKER_SECRET: "test" });
  const sockets: WebSocket[] = [];
  try {
    let log = "";
    for await (const part of child.stdout) {
      log += new TextDecoder().decode(part);
      if (/listening:\d+/.test(log)) break;
    }
    const port = log.match(/listening:(\d+)/)?.[1];
    if (!port) throw new Error(log);
    await run(async (worker) => {
      const ws = new WebSocket("ws://127.0.0.1:" + port + "/ws");
      sockets.push(ws);
      ws.binaryType = "arraybuffer";
      await new Promise<void>((resolve, reject) => {
        ws.onopen = () => resolve();
        ws.onerror = () => reject(new Error("WebSocket connection failed"));
      });
      ws.send(encode(worker ? {
        type: "i_am_worker", worker_secret: "test",
        worker_config: { worker_type: worker, max_batch_size: 1 },
      } : { type: "i_am_server", version: "1.0.1" }));
      return ws;
    });
  } finally {
    for (const ws of sockets) ws.close();
    child.kill();
    await child.exited;
    rmSync(dir, { recursive: true, force: true });
  }
}

function request(server: WebSocket, workers: string[], timeout_ms?: number) {
  const responses: WorkerResponse[] = [];
  server.onmessage = ({ data }) => responses.push(decode(new Uint8Array(data)));
  server.send(encode({
    type: "worker_request",
    resources: [{ id: "frame", type: "image", data: new Uint8Array([1, 2]) }],
    jobs: workers.map(worker_type => ({
      job_id: worker_type, worker_type, timeout_ms, input: { image: { __type: "resource-ref", id: "frame" } },
    })),
  }));
  return responses;
}

function dispatched(ws: WebSocket) {
  return new Promise<{ id: string; image: string }>((resolve) => {
    ws.onmessage = ({ data }) => resolve(decode(new Uint8Array(data)).inputs[0]);
  });
}

function reply(ws: WebSocket, id: string) {
  ws.send(encode({ type: "worker_output", output: [{ id, response: "ok" }, { id, response: "again" }] }));
}

test("disconnect completes only the affected job and keeps shared frames until the last reply", () =>
  engineTest(async (connect) => {
    const a = await connect("a");
    const b = await connect("b");
    const server = await connect();
    const sent = Promise.all([dispatched(a), dispatched(b)]);
    const responses = request(server, ["a", "b"]);
    const [first, second] = await sent;
    expect(first.image).toBe(second.image);
    a.close();
    await until(() => responses.length > 0, "no disconnect response");
    expect(responses[0]?.job_id).toBe("a");
    expect(responses[0]?.output.error).toMatch(/disconnect/i);
    expect(existsSync(second.image)).toBe(true);
    reply(b, second.id);
    await until(() => responses.length === 2 && !existsSync(second.image), "shared frame leaked");
    expect(responses[1]?.output.response).toBe("ok");
  }), 30000);

test("closing the requester releases its frame even if the worker never replies", () =>
  engineTest(async (connect) => {
    const worker = await connect("a");
    const server = await connect();
    const sent = dispatched(worker);
    request(server, ["a"]);
    const job = await sent;
    expect(existsSync(job.image)).toBe(true);
    server.close();
    await until(() => !existsSync(job.image), "abandoned frame leaked");
  }), 30000);

test("only the assigned worker can finish a job, and a late reply cannot replace the next result", () =>
  engineTest(async (connect) => {
    const worker = await connect("a");
    const other = await connect("other");
    const server = await connect();
    const first = dispatched(worker);
    const timed = request(server, ["a"], 200);
    const expired = await first;
    reply(other, expired.id);
    await until(() => timed.length > 0 && !existsSync(expired.image), "attempt did not expire");
    expect(timed[0]?.output.interrupted).toBe(true);
    const next = dispatched(worker);
    const responses = request(server, ["a"]);
    const live = await next;
    expect(live.id).not.toBe(expired.id);
    reply(worker, expired.id);
    reply(worker, live.id);
    await until(() => responses.length === 1 && !existsSync(live.image), "normal reply not delivered");
    expect(responses[0]?.output).toMatchObject({ id: "a", response: "ok" });
  }), 30000);

async function exerciseAdapter(exhaust: boolean) {
  const attempts: string[] = [];
  const events: string[] = [];
  const server = Bun.serve({
    hostname: "127.0.0.1", port: 0,
    fetch(req, server) {
      if (server.upgrade(req)) return;
      return new Response(new Uint8Array([1, 2]));
    },
    websocket: {
      message(ws, data) {
        if (typeof data === "string") {
          const msg = JSON.parse(data);
          if (msg.type === "register") {
            ws.send(JSON.stringify({ type: "registered", data: { key: "test" } }));
            ws.send(JSON.stringify({ type: "vlm_trigger", data: {
              agent_id: "agent", service_id: "camera", frame_id: "frame",
            } }));
          }
          if (msg.type === "event") events.push(msg.data.data.summary);
          return;
        }
        const request = decode(data);
        if (request.type !== "worker_request") return;
        const id = request.jobs[0].job_id;
        attempts.push(id);
        const respond = (job_id: string, output: object) =>
          ws.send(encode({ type: "worker_response", job_id, output }));
        if (exhaust) {
          respond(id, { interrupted: true, error: "Worker disconnected" });
        } else if (attempts.length === 2) {
          respond(attempts[0]!, { response: "stale" });
          respond(id, { response: "current" });
          respond(id, { response: "duplicate" });
        }
      },
    },
  });
  const http = "http://127.0.0.1:" + server.port;
  const url = "ws://127.0.0.1:" + server.port;
  const child = launch("src/relay_worker_adapter.ts", {
    RELAY_HTTP_BASE: http, RELAY_WS_URL: url, ENGINE_WS_URL: url, ENGINE_WORKER_TYPE: "vlm",
    MAX_JOB_RETRIES: "1", IN_FLIGHT_TIMEOUT_MS: "500",
  });
  let errors = "";
  const drain = (async () => {
    for await (const chunk of child.stderr) errors += new TextDecoder().decode(chunk);
  })();
  try {
    await until(() => exhaust ? errors.includes("Inference job failed") : events.length > 0, "no terminal result")
      .catch(error => { throw new Error([error, attempts.length, errors].join(" / ")); });
    expect(attempts).toHaveLength(2);
    expect(attempts[1]).not.toBe(attempts[0]);
    expect(events).toEqual(exhaust ? [] : ["current"]);
    if (exhaust) expect(errors).toContain("Worker disconnected");
  } finally {
    child.kill();
    await child.exited;
    await drain;
    server.stop(true);
  }
}

test("adapter timeout ignores late and duplicate results after retry", () => exerciseAdapter(false), 30000);
test("adapter bounds interrupted retries and reports failure without an incident", () => exerciseAdapter(true), 30000);
