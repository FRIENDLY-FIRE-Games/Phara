"use strict";
// Exact separately reviewed actual bridge artifact. No previous release proof
// is relabeled, no externally supplied pin is accepted. Fixture only until
// both independently reviewed native compatibility receipts exist.
const previous=require('./native-bundled-board-server-fixture.cjs');
const fixed={"appArchiveSHA256":"15a8e14a4c16d3e61df11494c2a0545001181ea5ee8329a192366cbfba5b877c","appConfigID":"sha256:eee3a70c4146c27c3796a77257ecac682b72fe7de3c16bfd29c0ec0fbcc27eb9","appImage":"sha256:f956411635fc334175dde465037481cc201a034054eaf706e6d5d1b1338d4679","appManifestID":"sha256:f956411635fc334175dde465037481cc201a034054eaf706e6d5d1b1338d4679","artifactId":18449816946,"artifactSHA256":"c03924686be5e67554cb6ed3802156d589cceaf07adf2df2cac6faef607d922f","attempt":1,"backupArchiveSHA256":"3692d8b6e5223981c9fd09c45c4078e33ae7d4dd7ee5eb041f8fc4f199a59705","backupConfigID":"sha256:20603e6b58ca52dbd9a7ad63f85a3327d0201fa20e53d3da70b2b110bebc90aa","backupManifestID":"sha256:709ad72f83322045a8ae35b4b83af3caa972b3f214abc473d717859c6b512ab3","deployRun":53259180740,"markerSHA256":{"presence":"426f510bb1dfc39f25cd8718919f2008f9d2a569520cba567b70405094d97a70","voice":"8d9b0b1cbcd620496c64dfd7ea8aba56aaa2d7c45d9b2674aa664dd1a3a63cd4"},"observationSHA256":"0481955d758ab82f738478b21639e15899b81eec15c2eec5efc1b6e9ab651349","schema":{"messenger":13,"workspace":74},"source":"a4313ce1efc8db8183962b00b9167ea1714288ef22536284f0edc28521fc4cd4","tree":"f40ceb695ef701d4f61a3f32f7df82af397ac726e268ab07ee102c69fa04ec42"};
Object.freeze(fixed.markerSHA256);Object.freeze(fixed.schema);
const SERVER=Object.freeze(fixed);
function requireServer(){if(arguments.length)throw Error('fixed discussion server pin');return previous.requireServer(SERVER);}
function verifyActualDeployment(i,io){return previous.verifyActualDeployment(i,io,requireServer());}
module.exports={SERVER,requireServer,verifyActualDeployment};
if(require.main===module){try{if(process.argv.length!==2)throw Error('fixed discussion server pin');process.stdout.write(JSON.stringify(requireServer()));}catch(e){console.error(e.message);process.exitCode=1;}}
