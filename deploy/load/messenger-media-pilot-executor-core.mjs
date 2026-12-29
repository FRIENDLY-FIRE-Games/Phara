// Isolated fixture transition engine; adapters are fixed, not user commands.
export const plan=Object.freeze({
  prepare:["validate-fixture","capture-baseline","verify-baseline"],
  activate:["write-transition","stage-pilot-config","move-caddy-private","start-turn","start-mux","verify-shared-tls","mark-enabled"],
  rollback:["write-rollback","stop-only-turn","stop-only-mux","restore-original-config","restore-original-caddy","verify-original-identity-and-health","clear-fixture-markers"]
});
export async function executeFixturePilot(adapter) {
  const call=async(method,...args)=>{adapter.observeStage?.(method);return await adapter[method](...args);};
  // Nothing is mutated if validation or baseline proof fails.
  await call("validate");
  const baseline=await call("captureBaseline");
  await call("verifyBaseline",baseline);
  await call("writeTransition");
  let activationError=null,rollbackError=null;
  try {
    await call("stagePilotConfig");
    await call("moveCaddyPrivate");
    await call("startTurn");
    await call("startMux");
    await call("verifySharedTLS");
    await call("markEnabled");
  } catch (error) {
    adapter.observeFailure?.(error);
    activationError="pilot-activation-failed";
  }
  try {
    await call("writeRollback");
    await call("stopTurn");
    await call("stopMux");
    await call("restoreOriginalConfig",baseline);
    await call("restoreOriginalCaddy",baseline);
    await call("verifyBaseline",baseline);
    await call("clearMarkers");
  } catch (error) {
    adapter.observeFailure?.(error);
    rollbackError="pilot-rollback-incomplete";
  }
  // Errors are fixed categories; never reflect a command, token, or cert.
  return {activated:activationError===null,rolledBack:rollbackError===null,activationError,rollbackError};
}
