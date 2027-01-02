const port = Number(process.env.PORT || 8080);
Bun.serve({
  port,
  hostname: "0.0.0.0",
  fetch(req) {
    const url = new URL(req.url);
    if (url.pathname === "/healthz") return new Response("ok");
    return new Response("bun-example");
  },
});
console.log(`listening on ${port}`);
