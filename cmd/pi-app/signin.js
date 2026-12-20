async ({ origin, address, token, id }) => {
  const reply = (status) => window.chrome.webview.postMessage(id + ":" + status);
  if (window !== window.top || location.origin !== origin || location.pathname !== "/_p4/signed-in") {
    return reply("failed");
  }
  const key = "pi.sign-in";
  const request = { cache: "no-store", redirect: "error", signal: AbortSignal.timeout(5000) };
  try {
    if (!address) {
      const current = localStorage.getItem(key);
      if (current === null) return reply("none");
      const response = await fetch(origin + "/_p4/signed-in", {
        ...request,
        headers: { authorization: "Bearer " + current },
      });
      if (response.status === 401) {
        if (localStorage.getItem(key) === current) localStorage.removeItem(key);
        return reply("refused");
      }
      return reply(response.status === 200 ? "valid" : "failed");
    }
    const response = await fetch(address, {
      ...request,
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ token }),
    });
    if (response.status === 403) return reply("refused");
    if (response.status !== 200) return reply("failed");
    const result = await response.json();
    if (typeof result?.token !== "string" || !result.token) return reply("failed");
    localStorage.setItem(key, result.token);
    return reply("kept");
  } catch {
    return reply("failed");
  }
}
