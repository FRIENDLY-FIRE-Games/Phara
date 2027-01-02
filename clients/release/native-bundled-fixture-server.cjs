"use strict";
// Test fixture only. Select exactly one separately reviewed immutable proof;
// no source, image, digest or run can be supplied by a caller or environment.
function requireServer(){
 const board=process.env.PHARA_MODE1_EXPECT_BOARD??"0";
 if(board==="1"){if(process.env.PHARA_MODE1_EXPECT_DISCUSSIONS!=="1")throw Error("exact Board fixture requires current discussion lane");return require("./native-bundled-board-successor.cjs").requireServer();}
 if(board!=="0")throw Error("unsupported exact bundled Board fixture lane");
 const lane=process.env.PHARA_MODE1_EXPECT_DISCUSSIONS??"0";
 if(lane==="0")return require("./native-bundled-previous-server-fixture.cjs").requireServer();
 if(lane==="1")return require("./native-bundled-discussion-successor.cjs").requireServer();
 throw Error("unsupported exact bundled fixture lane");
}
module.exports={requireServer};
if(require.main===module){try{if(process.argv.length!==2)throw Error("fixed successor fixture selector");process.stdout.write(JSON.stringify(requireServer()));}catch(e){console.error(e.message);process.exitCode=1;}}
