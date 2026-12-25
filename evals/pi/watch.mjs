// Follows the host page's stream of states.
import http from "node:http";

export function watch(base, seen = () => {}) {
  const page = { state: null };
  const waiting = new Set();
  const req = http.get(`${base}/api/host/events`, { agent: false }, (res) => {
    let text = "";
    res.setEncoding("utf8");
    res.on("data", (chunk) => {
      text += chunk;
      for (let end; (end = text.indexOf("\n\n")) >= 0; text = text.slice(end + 2)) {
        if (!text.startsWith("data: ")) continue;
        page.state = JSON.parse(text.slice(6, end));
        seen(page.state);
        for (const check of waiting) check();
      }
    });
    res.on("error", () => {});
  });
  req.on("error", () => {});
  page.close = () => req.destroy();
  page.until = (wanted, ms = 10000) => new Promise((resolve) => {
    const finish = (ok) => { clearTimeout(timer); waiting.delete(check); resolve(ok); };
    const check = () => { if (page.state && wanted(page.state)) finish(true); };
    const timer = setTimeout(() => finish(false), ms);
    waiting.add(check);
    check();
  });
  return page;
}
