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
    private static boolean boardID(Object v){return v instanceof String&&LibraryPageRepresentation.uuid((String)v);}
    private static boolean bounded(Object v,double lo,double hi){return v instanceof Number&&Double.isFinite(((Number)v).doubleValue())&&((Number)v).doubleValue()>=lo&&((Number)v).doubleValue()<=hi;}
    private static boolean coord(Object v){return bounded(v,-1e7,1e7);}
    private static boolean boardMeta(JSONObject b,long space)throws Exception{return shape(b,"id spaceId schema generation revision","")&&boardID(b.get("id"))&&sameId(b.get("spaceId"),space)&&sameId(b.get("schema"),1)&&pos(b.get("generation"))&&integer(b.get("revision"),0);}
    private static boolean boardSame(JSONObject a,JSONObject b)throws Exception{return a.getString("id").equals(b.getString("id"))&&a.getLong("spaceId")==b.getLong("spaceId")&&a.getLong("schema")==b.getLong("schema")&&a.getLong("generation")==b.getLong("generation")&&a.getLong("revision")==b.getLong("revision");}
    private static boolean boardEndpoint(JSONObject x,Map<String,JSONObject> ids)throws Exception{
        if(shape(x,"point","")){JSONObject p=x.getJSONObject("point");return shape(p,"x y","")&&coord(p.get("x"))&&coord(p.get("y"));}
        if(shape(x,"anchor","")){JSONObject a=x.getJSONObject("anchor");return shape(a,"objectId side","")&&ids.containsKey(a.getString("objectId"))&&Arrays.asList("top","right","bottom","left").contains(a.get("side"));}return false;
    }
    private static boolean boardPage(JSONObject v,long space)throws Exception{
        if(!shape(v,"snapshot labels lines",""))return false;JSONObject s=v.getJSONObject("snapshot"),b=s.getJSONObject("board"),a=s.getJSONObject("access");
        if(!shape(s,"board access objects","")||!boardMeta(b,space)||!shape(a,"canComment canEdit","")||!type(a,"canComment canEdit",AndroidLibraryPageValidator::bool))return false;
        JSONArray objects=s.getJSONArray("objects");if(objects.length()>200)return false;Map<String,JSONObject> ids=new HashMap<>();String previous="";long rev=b.getLong("revision");
        for(int i=0;i<objects.length();i++){JSONObject o=objects.getJSONObject(i),g=o.getJSONObject("geometry");String id=o.getString("id");
            if(!shape(o,"id boardId kind revision geometry","parentId")||!boardID(o.get("id"))||id.compareTo(previous)<=0||!b.getString("id").equals(o.get("boardId"))||!Arrays.asList("frame","group","sticky","text","shape","connector","stroke","media","reference","mind-map","table","kanban","timeline").contains(o.get("kind"))||!pos(o.get("revision"))||o.getLong("revision")>rev||o.has("parentId")&&!boardID(o.get("parentId"))||!shape(g,"x y width height rotation","")||!coord(g.get("x"))||!coord(g.get("y"))||!bounded(g.get("width"),0,1e7)||g.getDouble("width")<=0||!bounded(g.get("height"),0,1e7)||g.getDouble("height")<=0||!bounded(g.get("rotation"),-360,360))return false;
            ids.put(id,o);previous=id;
        }
        for(JSONObject o:ids.values()){JSONObject cur=o;int depth=0;while(cur.has("parentId")){cur=ids.get(cur.getString("parentId"));if(cur==null||++depth>16||cur==o)return false;}}
        List<String> colors=Arrays.asList("sand","sky","mint","rose","slate");
        for(String kind:new String[]{"labels","lines"}){JSONObject p=v.getJSONObject(kind),mb=p.getJSONObject("board");if(!shape(p,"board kind labels lines","")||!kind.equals(p.get("kind"))||!boardMeta(mb,space)||!boardSame(mb,b))return false;
            JSONArray rows=p.getJSONArray(kind);if(rows.length()>32||p.getJSONArray(kind.equals("labels")?"lines":"labels").length()!=0)return false;previous="";
            for(int i=0;i<rows.length();i++){JSONObject row=rows.getJSONObject(i);if(!colors.contains(row.get("color")))return false;
                if(kind.equals("labels")){String id=row.getString("objectId"),label=row.getString("label");if(!shape(row,"objectId label color","")||!ids.containsKey(id)||id.compareTo(previous)<=0||!(row.get("label") instanceof String)||label.codePointCount(0,label.length())>500||label.getBytes(StandardCharsets.UTF_8).length>2000||label.codePoints().anyMatch(x->x<32&&x!=10||x>=127&&x<=159))return false;previous=id;}
                else{String id=row.getString("id");JSONObject from=row.getJSONObject("from"),to=row.getJSONObject("to");if(!shape(row,"id revision from to color arrow","")||!boardID(row.get("id"))||id.compareTo(previous)<=0||ids.containsKey(id)||!pos(row.get("revision"))||row.getLong("revision")>rev||!bool(row.get("arrow"))||!boardEndpoint(from,ids)||!boardEndpoint(to,ids)||from.has("anchor")&&to.has("anchor")&&from.getJSONObject("anchor").getString("objectId").equals(to.getJSONObject("anchor").getString("objectId"))||from.has("point")&&to.has("point")&&from.getJSONObject("point").getDouble("x")==to.getJSONObject("point").getDouble("x")&&from.getJSONObject("point").getDouble("y")==to.getJSONObject("point").getDouble("y"))return false;previous=id;}
            }
        }return true;
    }
    @Override public boolean valid(byte[] bytes,LibraryPageRepresentation.Selection selection) throws Exception {JSONObject x=parse(bytes);switch(selection.kind){case "board":return bytes.length<=384*1024&&boardPage(x,selection.id);case "folder":return folderPage(x,selection.id);case "tree":return tree(x);case "document":return manual(x,selection.id,false);case "editable":return manual(x,selection.id,true);case "version":return version(x,selection.id);default:return false;}}
    @Override public String currentServerScope(byte[] bytes,long account) throws Exception {JSONObject x=parse(bytes);if(!integer(x.get("accountId"),1)||x.getLong("accountId")!=account||!(x.get("serverScope") instanceof String)||!LibraryPageRepresentation.uuid(x.getString("serverScope")))throw new IllegalArgumentException("cache-session");return x.getString("serverScope");}
}