import http from "node:http";

const port = Number(process.env.PORT || 8080);
http.createServer((req, res) => {
  res.setHeader("Content-Type", "text/plain");
  if (req.url === "/healthz") {
    res.end("ok");
  } else {
    res.end("node-example");
  }
}).listen(port, "0.0.0.0", () => console.log(`listening on ${port}`));
