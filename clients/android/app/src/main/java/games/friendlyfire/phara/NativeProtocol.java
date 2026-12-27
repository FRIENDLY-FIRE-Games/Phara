package games.friendlyfire.phara;

/** Testable protocol checks, independent of Android WebView objects. */
final class NativeProtocol {
    static boolean validFrame(String expected,String source,String current,boolean main){
        return main&&ServerAddress.sameOrigin(expected,source)&&ServerAddress.sameOrigin(expected,current);
    }
    static boolean messengerFrame(String origin,String url,boolean main){
        if(!main||!ServerAddress.sameOrigin(origin,url))return false;
        try{String path=java.net.URI.create(url).getRawPath();return "/messenger".equals(path)||"/messenger/".equals(path);}catch(Exception e){return false;}
    }
    static boolean messengerContext(String origin,String url,boolean main,boolean signedIn,String service){
        if(!main||!ServerAddress.sameOrigin(origin,url))return false;
        if(!signedIn)return true;return messengerFrame(origin,url,true)=="messenger".equals(service)&&consoleFrame(origin,url,true)=="system-console".equals(service);
    }
    static boolean consoleFrame(String origin,String url,boolean main){
        if(!main||!ServerAddress.sameOrigin(origin,url))return false;
        try{java.net.URI uri=java.net.URI.create(url);if(!"/".equals(uri.getRawPath())||uri.getRawQuery()==null)return false;int count=0;boolean match=false;for(String part:uri.getRawQuery().split("&")){String[] pair=part.split("=",2);String key=java.net.URLDecoder.decode(pair[0],"UTF-8");if("space".equals(key)||"document".equals(key))return false;if("service".equals(key)){count++;match=pair.length==2&&"system-console".equals(java.net.URLDecoder.decode(pair[1],"UTF-8"));}}return count==1&&match;}catch(Exception invalid){return false;}
    }
    static String tabRoute(String id,long spaceId,boolean directory,boolean launcher,boolean messenger){
        return tabRoute(id,spaceId,directory,launcher,messenger,false);
    }
    static String tabRoute(String id,long spaceId,boolean directory,boolean launcher,boolean messenger,boolean console){
        if(!ServerAddress.validId(id))throw new IllegalArgumentException("invalid-tab");
        if(console)return "/?service=system-console&nativeInstance="+id;
        return (messenger?"/messenger/?":launcher?"/?nativeTab=new&service=launcher&":spaceId>0?"/?space="+spaceId+"&":directory?"/?nativeTab=new&":"/?")+"nativeInstance="+id;
    }
    static String sessionCookie(String raw){
        if(raw==null)return null;
        String found=null;
        for(String cookie:raw.split(";")){
            String value=cookie.trim();
            int separator=value.indexOf('=');String name=(separator<0?value:value.substring(0,separator)).trim();
            if("__Host-phara_session".equals(name)){
                if(found!=null||!value.matches("__Host-phara_session=[A-Za-z0-9_-]{43}"))return null;
                found=value;
            }
        }
        return found;
    }
    /** Reserve the request code until its result, even if the original callback is cancelled. */
    static final class FilePickerGate {
        private boolean outstanding;
        boolean begin(){if(outstanding)return false;outstanding=true;return true;}
        boolean complete(){if(!outstanding)return false;outstanding=false;return true;}
    }
    static boolean pickerURI(String raw,String privateAuthority){
        if(raw==null||raw.length()>8192)return false;
        try{
            java.net.URI uri=new java.net.URI(raw);
            String authority=uri.getRawAuthority();
            return "content".equals(uri.getScheme())&&authority!=null&&authority.matches("[A-Za-z0-9_.-]+")&&!authority.equalsIgnoreCase(privateAuthority)&&!uri.isOpaque();
        }catch(Exception invalid){return false;}
    }
    static String externalHttpURL(String raw){
        if(raw==null||raw.length()>2048||!raw.matches("(?is)^https?://.*")||raw.indexOf('\\')>=0)return null;
        for(int i=0;i<raw.length();i++)if(Character.isISOControl(raw.charAt(i))||Character.isWhitespace(raw.charAt(i)))return null;
        try{
            java.net.URI url=new java.net.URI(raw);
            if(url.getHost()==null||url.getRawUserInfo()!=null||url.isOpaque()||url.getPort()==0||url.getPort()>65535||url.getRawAuthority().endsWith(":"))return null;
            return url.toASCIIString();
        }catch(Exception invalid){return null;}
    }
    // A native icon is a tiny in-memory PNG, never a URL or arbitrary image format.
    static byte[] emojiPNG(String raw){
        if(raw==null||raw.length()>8192||!raw.matches("[A-Za-z0-9+/]+={0,2}"))return null;
        final byte[] data;
        try{data=java.util.Base64.getDecoder().decode(raw);}catch(IllegalArgumentException invalid){return null;}
        if(!java.util.Base64.getEncoder().encodeToString(data).equals(raw)||data.length<45)return null;
        java.nio.ByteBuffer bytes=java.nio.ByteBuffer.wrap(data);
        if(bytes.getLong(0)!=0x89504E470D0A1A0AL)return null;
        boolean header=false,image=false;
        for(int offset=8;offset+12<=data.length;){
            int length=bytes.getInt(offset);if(length<0||length>data.length-offset-12)return null;
            int end=offset+12+length;
            String type=new String(data,offset+4,4,java.nio.charset.StandardCharsets.US_ASCII);
            switch(type){case "IHDR":case "IDAT":case "IEND":case "sRGB":case "pHYs":case "gAMA":case "cHRM":case "PLTE":case "tRNS":break;default:return null;}
            if(!header){if(!"IHDR".equals(type)||length!=13||bytes.getInt(offset+8)!=32||bytes.getInt(offset+12)!=32||data[offset+16]!=8)return null;header=true;}
            else if("IHDR".equals(type))return null;
            if("IDAT".equals(type))image=true;
            if("IEND".equals(type))return length==0&&end==data.length&&image?data:null;
            offset=end;
        }
        return null;
    }
    static boolean profileSupported(boolean multiple,String origin,String profile){
        return "legacy".equals(profile)?ServerAddress.OFFICIAL.equals(origin):multiple&&profile!=null&&profile.startsWith("phara-")&&ServerAddress.validId(profile.substring(6));
    }
}
