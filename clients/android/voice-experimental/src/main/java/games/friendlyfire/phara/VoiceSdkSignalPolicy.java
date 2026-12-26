package games.friendlyfire.phara;

import java.net.URI;
import java.net.URLDecoder;
import java.util.ArrayList;
import java.util.List;

/** Exact experimental compatibility layer. Existing shared policy validates every other parameter. */
final class VoiceSdkSignalPolicy {
    static final String VERSION="2.32.0", CAPABILITIES="CAP_PACKET_TRAILER,CAP_COMPRESSION_DEFLATE_RAW";
    static final class Plan {
        final String url,cookie,origin,account;
        private Plan(VoiceNativeSignalPolicy.Plan base){url=base.url+"&capabilities=CAP_PACKET_TRAILER%2CCAP_COMPRESSION_DEFLATE_RAW";cookie=base.cookie;origin=base.origin;account=base.account;}
        @Override public String toString(){return "VoiceSdkSignalPlan[redacted]";}
    }
    static Plan plan(VoiceMediaAdmission.Scope scope,String url,String method,String authorization,String expectedToken,String selectedCookie,boolean current){
        if(url==null||url.length()>16384)return null;
        try{
            URI uri=URI.create(url);String query=uri.getRawQuery();if(query==null||uri.getRawFragment()!=null)return null;
            List<String> reviewed=new ArrayList<>();String sdk=null,version=null,capabilities=null;
            for(String pair:query.split("&",-1)){
                int sep=pair.indexOf('=');if(sep<1)return null;String key=pair.substring(0,sep),value=URLDecoder.decode(pair.substring(sep+1),"UTF-8");
                if("sdk".equals(key)){if(sdk!=null)return null;sdk=value;}else if("version".equals(key)){if(version!=null)return null;version=value;}else if("capabilities".equals(key)){if(capabilities!=null)return null;capabilities=value;continue;}
                reviewed.add(pair);
            }
            if(!"android".equals(sdk)||!VERSION.equals(version)||!CAPABILITIES.equals(capabilities))return null;
            String base=url.substring(0,url.indexOf('?'))+"?"+String.join("&",reviewed);
            VoiceNativeSignalPolicy.Plan allowed=VoiceNativeSignalPolicy.plan(scope,base,method,authorization,expectedToken,selectedCookie,current);
            if(allowed==null)return null;Plan result=new Plan(allowed);return URI.create(result.url).getRawQuery().length()<=16384?result:null;
        }catch(Exception e){return null;}
    }
}
