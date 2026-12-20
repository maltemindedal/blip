// Drive the embedded page without a browser. Hold open and close events until
// after the second click so both transition races are deterministic.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const page = fs.readFileSync('internal/server/testpage.html', 'utf8');
const [, script] = page.match(/<script>([\s\S]*?)<\/script>/);
const elements = {};
const document = {
    getElementById(id) {
        return elements[id] ??= {
            addEventListener(event, handler) { this[event] = handler; },
            appendChild() {},
        };
    },
    createElement() { return {}; },
};
const sockets = [];
class WebSocket {
    static OPEN = 1;
    readyState = 0;
    constructor() { sockets.push(this); }
    close() { this.readyState = 2; }
}
vm.runInNewContext(script, { document, WebSocket, location: { protocol: 'https:', host: 'example.test' } });

const { connectButton, sendButton } = elements;
connectButton.click();
connectButton.click();
assert.equal(sockets.length, 1, 'second click while connecting opened another socket');
assert.equal(connectButton.disabled, true);
sockets[0].readyState = WebSocket.OPEN;
sockets[0].onopen();
assert.equal(connectButton.disabled, false);
assert.equal(sendButton.disabled, false);
connectButton.click();
connectButton.click();
assert.equal(sockets.length, 1, 'second click while closing opened another socket');
assert.equal(sendButton.disabled, true);
assert.equal(connectButton.disabled, true);
sockets[0].onclose();
assert.equal(connectButton.disabled, false);
connectButton.click();
assert.equal(sockets.length, 2);
sockets[1].onerror();
sockets[1].onclose();
assert.equal(connectButton.disabled, false);
assert.equal(sendButton.disabled, true);
console.log('Test page handled repeated clicks, reconnect and failed handshake');
