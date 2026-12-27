import {test} from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
const compiled=await build({entryPoints:[new URL("./src/admin-users-model.ts",import.meta.url).pathname.replace(/^\/(?=[A-Za-z]:)/,"")],bundle:true,format:"esm",platform:"node",write:false});
const {adminUsersQuery,decodeAdminUsers}=await import("data:text/javascript;base64,"+Buffer.from(compiled.outputFiles[0].text).toString("base64"));
const active={id:7,email:"admin@example.invalid",displayName:"Fixture",handle:"fixture",role:"admin",status:"active",activatedAt:"2026-01-01T00:00:00Z"};
const invited={id:5,email:"pending@example.invalid",role:"member",status:"invited"},inactive={id:4,email:"inactive@example.invalid",role:"member",status:"inactive"};
const page={users:[active,invited,inactive],asOf:"2026-01-02T00:00:00Z",limit:50,scanLimit:10000,scanLimited:false};
test("read-only directory filter encodes numeric ID or actual profile/email search",()=>{
 assert.equal(adminUsersQuery({query:"7",status:"active",role:"admin"}),"/api/auth/admin/users?id=7&status=active&role=admin");assert.equal(adminUsersQuery({query:"@fixture",status:"",role:"member"},80),"/api/auth/admin/users?q=%40fixture&role=member&before=80");assert.equal(adminUsersQuery({query:"",status:"",role:""}),"/api/auth/admin/users");
 for(const f of [{query:"00",status:"",role:""},{query:"Name\nOther",status:"",role:""},{query:"",status:"deactivated",role:""},{query:"",status:"",role:"owner"}])assert.equal(adminUsersQuery(f),undefined);
});
test("actual activation/role metadata only and bounded descending pages",()=>{
 const clean=decodeAdminUsers({...page,users:[{...active,token:"synthetic"},invited,inactive]});assert.ok(clean);assert.equal(clean.users[0].token,undefined);assert.equal(clean.users[1].activatedAt,undefined);assert.equal(clean.users[1].displayName,undefined);assert.equal(clean.users[2].status,"inactive");
 for(const bad of [{...page,users:[invited,active]},{...page,users:[{...active,role:"space-admin"}]},{...page,users:[{...active,activatedAt:undefined}]},{...page,users:[{...invited,activatedAt:active.activatedAt}]},{...page,scanLimited:true},{...page,nextBefore:3}])assert.equal(decodeAdminUsers(bad),undefined);
 assert.equal(decodeAdminUsers({...page,users:[],scanLimited:true,nextBefore:10}).nextBefore,10);assert.equal(decodeAdminUsers(page,7),undefined);
});
