"use strict";
// Review-only placeholder. Fill exactly after the official d989 deployment,
// original verified artifact and independent locked observation are available.
const S=require("./native-bundled-server-successor.cjs");
const SERVER=null;
function requireServer(){const p=S.requireServer(SERVER);if(p.source!=="d989e0e113542c5d21bbdda0e2f3a493c2dbea39a7c3e96c28eef56921b1274d"||p.tree!=="8da8193b8d901a659e5f62f541778f182e3123b1ea29ef8fc11f27ea7b34905a")throw Error("exact Board successor absent");return p;}
module.exports={SERVER,requireServer};
