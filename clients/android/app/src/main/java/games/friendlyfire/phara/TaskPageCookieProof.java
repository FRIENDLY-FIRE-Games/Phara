package games.friendlyfire.phara;

import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/** Cookie metadata is from the exact selected provider profile, never guest input. */
final class TaskPageCookieProof {
    static boolean exactRoute(String origin,String tab,long space,String url){
        // Native route uses both canonical orderings: a new workspace may append space
        // after its nativeInstance. No documents, services, duplicates or guest URL.
        return space>0&&ServerAddress.validId(tab)&&(
            (origin+"/?space="+space+"&nativeInstance="+tab).equals(url)||
            (origin+"/?nativeInstance="+tab+"&space="+space).equals(url));
    }
    static String current(String origin,String header,List<String> infos){
        String host;try{if(!origin.equals(ServerAddress.canonical(origin)))return null;host=java.net.URI.create(origin).getHost();}catch(Exception denied){return null;}
        String expected=NativeProtocol.sessionCookie(header);
        if(expected==null||infos==null||infos.size()>256)return null;
        String found=null;
        for(String info:infos){
            if(info==null||info.length()>8192)return null;
            String[] parts=info.split(";",-1);String first=parts[0].trim();
            int eq=first.indexOf('=');
            if(!"__Host-phara_session".equals((eq<0?first:first.substring(0,eq)).trim()))continue;
            if(found!=null||!expected.equals(first))return null;
            Set<String> attrs=new HashSet<>();
            for(int i=1;i<parts.length;i++){
                String part=parts[i].trim();int at=part.indexOf('=');
                String name=(at<0?part:part.substring(0,at)).toLowerCase(Locale.ROOT);
                String value=at<0?"":part.substring(at+1);
                if(!attrs.add(name))return null;
                switch(name){
                    case "secure":case "httponly":if(at>=0)return null;break;
                    case "path":if(!"/".equals(value))return null;break;
                    case "domain":if(host==null||host.startsWith(".")||!host.equals(value))return null;break;
                    case "samesite":if(!"strict".equalsIgnoreCase(value))return null;break;
                    case "expires":if(value.isEmpty())return null;break;
                    case "max-age":if(!value.matches("[1-9][0-9]{0,15}"))return null;break;
                    case "priority":if(!value.matches("(?i)low|medium|high"))return null;break;
                    // Domain cookies use a leading dot in Chromium canonical metadata;
                    // app requires exact undotted host above. Partitioned/unknown deny.
                    default:return null;
                }
            }
            if(!attrs.containsAll(java.util.Arrays.asList("secure","httponly","path","domain","samesite")))return null;
            found=first;
        }
        return found;
    }
}