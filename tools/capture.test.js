const {test} = require('node:test');
const assert = require('node:assert/strict');

function browser(frames, clip) {
  let i = 0, painted = false;
  return {
    async evaluate() { painted = true; },
    async call(method, options) {
      assert.equal(method, 'Page.captureScreenshot');
      assert.equal(options.format, 'png');
      assert.equal(options.captureBeyondViewport, !!clip);
      assert.deepEqual(options.clip, clip);
      assert.ok(painted);
      painted = false;
      if (i >= frames.length) throw new Error('too many samples');
      return {data: Buffer.from(frames[i++]).toString('base64')};
    },
    samples: () => i,
  };
}

test('whole views finish on the first pair of identical frames', async () => {
  const {stablePNG} = await import('./art/pin.mjs');
  const c = browser(['ready', 'ready']);
  assert.equal((await stablePNG(c, 'view')).toString(), 'ready');
  assert.equal(c.samples(), 2);
});

test('a modal crop waits for adjacent identical frames after repaint', async () => {
  const {stablePNG} = await import('./art/pin.mjs');
  const clip = {x: 20, y: 40, width: 240, height: 180, scale: 1};
  const c = browser(['one', 'two', 'one', 'final', 'final'], clip);
  assert.equal((await stablePNG(c, 'dialog', clip)).toString(), 'final');
  assert.equal(c.samples(), 5);
});

test('a changing view fails without returning a fallback capture', async () => {
  const {stablePNG} = await import('./art/pin.mjs');
  const c = browser(['a', 'b', 'c', 'a', 'b', 'c']);
  await assert.rejects(stablePNG(c, 'unstable'), /unstable did not produce two consecutive/);
  assert.equal(c.samples(), 6);
});
