"use strict";
// Fixed reviewed immutable 75/13 source only; null refuses before acquisition.
const {requireServer75}=require("./native-calendar-m075-admission-review.cjs");
module.exports={requireServer:requireServer75};
if(require.main===module){try{if(process.argv.length!==2)throw Error("fixed Calendar pin only");process.stdout.write(JSON.stringify(requireServer75()));}catch(e){console.error(e.message);process.exitCode=1;}}
