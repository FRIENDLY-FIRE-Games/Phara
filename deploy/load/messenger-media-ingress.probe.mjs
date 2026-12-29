import assert from "node:assert/strict";
import fs from "node:fs";
import net from "node:net";
import tls from "node:tls";
import { randomBytes } from "node:crypto";
import { anonymousAllocate, allocationResult } from "./messenger-media-metrics.mjs";
const host = "10.77.89.2", port = 443, ca = fs.readFileSync("/fixture/ca.crt");
function exchange(name, data, {trust = true, plain = false} = {}) {
    return new Promise(resolve => {
        let chunks = [], handshake = false, done = false;
        const socket = plain ? net.connect({host, port}) : tls.connect({host, port, servername: name, rejectUnauthorized: true, ...(trust ? {ca} : {})});
        const finish = code => {
            if (done) return; done = true; clearTimeout(timer);
            socket.destroy(); resolve({code, handshake, data: Buffer.concat(chunks)});
        };
        const timer = setTimeout(() => finish("timeout"), 7000);
        socket.on(plain ? "connect" : "secureConnect", () => { handshake = true; if(data) socket.write(data); });
        socket.on("data", chunk => {
            chunks.push(chunk);
            const bytes = Buffer.concat(chunks);
            if (bytes.length > 8192) finish("oversize");
            else if (name === "turn.fixture.invalid" && bytes.length >= 20 && bytes.length >= 20 + bytes.readUInt16BE(2)) finish("response");
        });
        socket.on("error", e => finish(e.code || "error"));
        socket.on("close", () => finish("closed"));
    });
}
const request = "GET /probe HTTP/1.1\r\nHost: app.fixture.invalid\r\nX-Forwarded-For: 8.8.8.8\r\nConnection: close\r\n\r\n";
let web;
for(let attempt=0;attempt<15;attempt++) {
    web = await exchange("app.fixture.invalid", request);
    if(web.handshake && web.data.length) break;
    await new Promise(r=>setTimeout(r,500));
}
assert.ok(web.handshake);
assert.match(web.data.toString(), /^HTTP\/1\.1 200 /);
assert.match(web.data.toString(), /\r\n\r\n10\.77\.89\.3$/);
const id = randomBytes(12);
const turn = await exchange("turn.fixture.invalid", anonymousAllocate(id));
assert.equal(turn.code, "response");
assert.ok(turn.handshake);
const allocation = allocationResult(turn.data, id);
assert.equal(allocation?.accepted, false);
assert.ok([401,403].includes(allocation.code));
const wrong = await exchange("not-app.fixture.invalid", request);
assert.equal(wrong.handshake, false);
assert.notEqual(wrong.code, "timeout");
const noSni = await exchange("", request);
assert.equal(noSni.handshake, false);
assert.notEqual(noSni.code, "timeout");
for(const name of ["app.fixture.invalid", "turn.fixture.invalid"]) {
    const untrusted = await exchange(name, null, {trust:false});
    assert.equal(untrusted.handshake, false);
    assert.ok(["UNABLE_TO_VERIFY_LEAF_SIGNATURE","SELF_SIGNED_CERT_IN_CHAIN","UNABLE_TO_GET_ISSUER_CERT_LOCALLY"].includes(untrusted.code));
}
const plain = await exchange("", request, {plain:true});
assert.equal(plain.data.length, 0);
assert.notEqual(plain.code,"timeout");
console.log("PASS exact HTTPS/TURN SNI; HTTPS client IP preserved despite spoofed HTTP header; TURN allocation denied; untrusted CA/unknown/no-SNI/plain rejected");
