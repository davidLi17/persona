// Runs inside the sandbox before the page scripts. Only the frame can create blob URLs for its opaque origin.
(() => {
  const { port1, port2 } = new MessageChannel();
  parent.postMessage("preview-images", "*", [port2]);
  const images = new Map();
  const pending = new WeakMap();
  port1.onmessage = ({ data: { ref, blob } }) => {
    const entry = images.get(ref);
    entry.url = blob ? URL.createObjectURL(blob) : "";
    for (const img of entry.waiting) {
      if (pending.get(img) === ref) img.src = entry.url;
    }
    entry.waiting.clear();
  };

  // Catch assignments even on detached images, before the browser requests a path on the app server.
  const proto = HTMLImageElement.prototype;
  const src = Object.getOwnPropertyDescriptor(proto, "src");
  Object.defineProperty(proto, "src", {
    ...src,
    set(value) {
      const ref = String(value).trim();
      pending.delete(this);
      if (!ref || /^(?:[a-z][a-z0-9+.-]*:|#|\/)/i.test(ref)) return src.set.call(this, value);
      if (!images.has(ref)) {
        images.set(ref, { waiting: new Set() });
        port1.postMessage(ref);
      }
      const entry = images.get(ref);
      if (entry.url !== undefined) return src.set.call(this, entry.url);
      pending.set(this, ref);
      entry.waiting.add(this);
    },
  });
})();
