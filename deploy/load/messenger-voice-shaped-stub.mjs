// Synthetic backend on one internal app bridge; no production app/auth.
import http from "node:http";
const server=http.createServer((req,res)=>{if(req.url==="/probe"&&req.headers["x-forwarded-for"]==="10.253.10.27"&&req.headers["x-phara-capability"]===undefined&&req.headers["x-phara-gateway-key"]===undefined){res.writeHead(200,{"Content-Type":"text/plain"});res.end("app-shape-ok");}else{res.writeHead(404);res.end();}});server.listen(8080,"0.0.0.0");
