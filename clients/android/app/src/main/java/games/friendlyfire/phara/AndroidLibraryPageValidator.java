package games.friendlyfire.phara;

import org.json.JSONArray;
import org.json.JSONObject;
import org.json.JSONTokener;
import java.nio.ByteBuffer;
import java.nio.charset.CodingErrorAction;
import java.nio.charset.StandardCharsets;
import java.util.*;

/** Exact authorized library representation DTOs; no generic JSON cache. */
final class AndroidLibraryPageValidator implements LibraryPageLiveBroker.Validator {
    private interface Check { boolean valid(Object value) throws Exception; }
    private static JSONObject parse(byte[] bytes) throws Exception {String text=StandardCharsets.UTF_8.newDecoder().onMalformedInput(CodingErrorAction.REPORT).onUnmappableCharacter(CodingErrorAction.REPORT).decode(ByteBuffer.wrap(bytes)).toString();JSONTokener parser=new JSONTokener(text);Object value=parser.nextValue();if(!(value instanceof JSONObject)||parser.nextClean()!=0)throw new IllegalArgumentException("cache-json");return (JSONObject)value;}
    private static boolean shape(JSONObject x,String required,String optional){Set<String> keys=new HashSet<>(Arrays.asList(required.split(" ")));for(String k:keys)if(!x.has(k))return false;if(!optional.isEmpty())keys.addAll(Arrays.asList(optional.split(" ")));Iterator<String> it=x.keys();while(it.hasNext())if(!keys.contains(it.next()))return false;return true;}
    private static boolean integer(Object v,long min){return (v instanceof Integer||v instanceof Long)&&((Number)v).longValue()>=min&&((Number)v).longValue()<=LibraryPageRepresentation.MAX_SAFE;}
    private static boolean nullable(Object v,Check check) throws Exception {return v==JSONObject.NULL||check.valid(v);}
    private static boolean type(JSONObject x,String names,Check check) throws Exception {for(String k:names.split(" "))if(!check.valid(x.get(k)))return false;return true;}
    private static boolean array(Object v,Check check,int max) throws Exception {if(!(v instanceof JSONArray))return false;JSONArray a=(JSONArray)v;if(a.length()>max)return false;for(int i=0;i<a.length();i++)if(!check.valid(a.get(i)))return false;return true;}
    private static boolean person(Object v) throws Exception {if(v==JSONObject.NULL)return true;if(!(v instanceof JSONObject))return false;JSONObject x=(JSONObject)v;return shape(x,"id handle displayName avatarRevision","avatarUrl")&&integer(x.get("id"),1)&&integer(x.get("avatarRevision"),0)&&type(x,"handle displayName",a->a instanceof String)&&(!x.has("avatarUrl")||x.get("avatarUrl") instanceof String);}
    private static boolean pos(Object v){return integer(v,1);}
    private static boolean str(Object v){return v instanceof String;}
    private static boolean bool(Object v){return v instanceof Boolean;}
    private static boolean optionalNullable(JSONObject x,String k,Check check) throws Exception{return !x.has(k)||nullable(x.get(k),check);}
    private static boolean sameId(Object v,long id){return integer(v,0)&&((Number)v).longValue()==id;}
    private static boolean folder(Object v) throws Exception {if(!(v instanceof JSONObject))return false;JSONObject x=(JSONObject)v;return shape(x,"id parentId name","parentDocumentId")&&pos(x.get("id"))&&nullable(x.get("parentId"),AndroidLibraryPageValidator::pos)&&str(x.get("name"))&&optionalNullable(x,"parentDocumentId",AndroidLibraryPageValidator::pos);}
    private static boolean folderPage(JSONObject x,long id) throws Exception {
        if(!shape(x,"folder folders documents",""))return false;Object current=x.get("folder");if(id==0?current!=JSONObject.NULL:!folder(current)||!sameId(((JSONObject)current).get("id"),id))return false;
        Set<Long> folders=new HashSet<>(),docs=new HashSet<>();return array(x.get("folders"),v->{if(!folder(v))return false;JSONObject f=(JSONObject)v;long child=f.getLong("id");return child!=id&&(id==0?f.get("parentId")==JSONObject.NULL:sameId(f.get("parentId"),id))&&folders.add(child);},512)&&array(x.get("documents"),v->{if(!(v instanceof JSONObject))return false;JSONObject f=(JSONObject)v;return shape(f,"id title published","")&&pos(f.get("id"))&&docs.add(f.getLong("id"))&&str(f.get("title"))&&bool(f.get("published"));},512);
    }
    private static boolean content(Object v) throws Exception {if(!(v instanceof JSONObject))return false;JSONObject x=(JSONObject)v;return shape(x,"title body","")&&str(x.get("title"))&&body(x.get("body"));}
    private static boolean body(Object v){return v instanceof JSONObject&&"doc".equals(((JSONObject)v).opt("type"));}
    private static boolean manual(JSONObject x,long id,boolean editable) throws Exception {
        if(!shape(x,"id folderId version generation canEdit mode published draft","parentDocumentId syncRevision retainedDrafts merged")||!sameId(x.get("id"),id)||!integer(x.get("version"),editable?0:1)||!pos(x.get("generation"))||!Boolean.valueOf(editable).equals(x.get("canEdit"))||!"manual".equals(x.get("mode"))||!nullable(x.get("folderId"),AndroidLibraryPageValidator::pos)||!optionalNullable(x,"parentDocumentId",AndroidLibraryPageValidator::pos)||x.has("syncRevision")&&!sameId(x.get("syncRevision"),0)||x.has("retainedDrafts")&&(!(x.get("retainedDrafts") instanceof JSONArray)||x.getJSONArray("retainedDrafts").length()!=0)||x.has("merged")&&!Boolean.FALSE.equals(x.get("merged")))return false;
        long version=x.getLong("version");if(version==0?x.get("published")!=JSONObject.NULL:!content(x.get("published")))return false;
        Object draft=x.get("draft");if(!editable)return draft==JSONObject.NULL;if(draft==JSONObject.NULL)return version>0;if(!(draft instanceof JSONObject))return false;JSONObject d=(JSONObject)draft;return shape(d,"title body baseVersion revision","")&&str(d.get("title"))&&body(d.get("body"))&&sameId(d.get("baseVersion"),version)&&pos(d.get("revision"));
    }
    private static boolean version(JSONObject x,long id) throws Exception {if(!shape(x,"version title author publishedAt body","authorPerson restoredFrom agentJobId")||!sameId(x.get("version"),id)||!str(x.get("title"))||!str(x.get("author"))||!str(x.get("publishedAt"))||!body(x.get("body"))||x.has("restoredFrom")&&!pos(x.get("restoredFrom"))||x.has("agentJobId")&&!pos(x.get("agentJobId"))||x.has("authorPerson")&&!person(x.get("authorPerson")))return false;try{java.time.Instant.parse(x.getString("publishedAt"));return true;}catch(Exception invalid){return false;}}
    private static boolean tree(JSONObject x) throws Exception {if(!shape(x,"nodes next","")||!nullable(x.get("next"),v->str(v)&&((String)v).matches("[A-Za-z0-9_-]{1,1024}")))return false;Set<String> ids=new HashSet<>();return array(x.get("nodes"),v->{if(!(v instanceof JSONObject))return false;JSONObject n=(JSONObject)v;return shape(n,"kind id title published parentKind parentId hasChildren","")&&Arrays.asList("folder","document").contains(n.get("kind"))&&pos(n.get("id"))&&ids.add(n.getString("kind")+":"+n.getLong("id"))&&str(n.get("title"))&&bool(n.get("published"))&&"root".equals(n.get("parentKind"))&&sameId(n.get("parentId"),0)&&bool(n.get("hasChildren"));},250);}
    @Override public boolean valid(byte[] bytes,LibraryPageRepresentation.Selection selection) throws Exception {JSONObject x=parse(bytes);switch(selection.kind){case "folder":return folderPage(x,selection.id);case "tree":return tree(x);case "document":return manual(x,selection.id,false);case "editable":return manual(x,selection.id,true);case "version":return version(x,selection.id);default:return false;}}
    @Override public String currentServerScope(byte[] bytes,long account) throws Exception {JSONObject x=parse(bytes);if(!integer(x.get("accountId"),1)||x.getLong("accountId")!=account||!(x.get("serverScope") instanceof String)||!LibraryPageRepresentation.uuid(x.getString("serverScope")))throw new IllegalArgumentException("cache-session");return x.getString("serverScope");}
}