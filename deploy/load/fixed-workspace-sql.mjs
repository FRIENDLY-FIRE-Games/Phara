// CI-only fixed current Workspace identity. All test-specific statements stay
// in their existing browser fixtures; this only proves the dedicated DB before use.
import { spawnSync } from "node:child_process";
export function assertFixedWorkspaceRecovery(){
  const nonce=process.env.PHARA_FIXED_WORKSPACE_FIXTURE_NONCE??"",oid=process.env.PHARA_FIXED_WORKSPACE_DB_OID??"";
  if(process.env.GITHUB_ACTIONS!=="true"||process.env.RUNNER_ENVIRONMENT!=="github-hosted"||process.env.PHARA_LOAD_URL!=="http://127.0.0.1:8081"||!/^[a-f0-9]{64}$/.test(nonce)||!/^[1-9][0-9]{0,9}$/.test(oid))throw Error("dedicated fixed Workspace recovery fixture required");
  const marker=`phara-fixed-fixture:${nonce}:recovery`;
  const sql=`SELECT current_database()='phara' AND current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND oid=${oid} AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')='${marker}') AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls);`;
  const result=spawnSync("docker",["run","--rm","-i","--network","host","-e","PGPASSWORD=fixture","postgres:17.12","psql","-XAtq","-h","127.0.0.1","-p","55432","-U","phara","-d","phara","--set=ON_ERROR_STOP=1"],{input:sql,encoding:"utf8",timeout:15000});
  if(result.status!==0||result.stdout.trim()!=="t")throw Error("fixed Workspace recovery marker or owner mismatch");
}
