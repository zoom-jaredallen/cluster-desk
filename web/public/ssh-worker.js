// One generation per worker. No persistent storage or external resources.
onmessage = async ({ data }) => {
  onmessage = null;
  try {
    importScripts("/ssh-runtime.js");
    const go = new Go();
    const response = await fetch("/ssh-generator.wasm", { cache: "no-cache" });
    const { instance } = await WebAssembly.instantiate(
      await response.arrayBuffer(),
      go.importObject,
    );
    self.phrase = data;
    await go.run(instance);
  } catch {
    postMessage(false);
  } finally {
    self.phrase = undefined;
    close();
  }
};
