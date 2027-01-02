"use strict";
// Test fixture only. Select exactly one separately reviewed immutable proof;
// no source, image, digest or run can be supplied by a caller or environment.
function requireServer(){
 const lane=process.env.PHARA_MODE1_EXPECT_DISCUSSIONS??"0";
 if(lane==="0")return require("./native-bundled-previous-server-fixture.cjs").requireServer();
 if(lane==="1")return require("./native-bundled-discussion-successor.cjs").requireServer();
 throw Error("unsupported exact bundled fixture lane");
}
module.exports={requireServer};
if(require.main===module){try{if(process.argv.length!==2)throw Error("fixed successor fixture selector");process.stdout.write(JSON.stringify(requireServer()));}catch(e){console.error(e.message);process.exitCode=1;}}
