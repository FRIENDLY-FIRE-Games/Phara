package games.friendlyfire.phara;

/** Testable protocol checks, independent of Android WebView objects. */
final class NativeProtocol {
    static boolean validFrame(String expected,String source,String current,boolean main){
        return main&&ServerAddress.sameOrigin(expected,source)&&ServerAddress.sameOrigin(expected,current);
    }
    static String sessionCookie(String raw){
        if(raw==null)return null;
        String found=null;
        for(String cookie:raw.split(";")){
            String value=cookie.trim();
            if(value.matches("__Host-phara_session=[A-Za-z0-9_-]{43}")){
                if(found!=null)return null; // Ambiguous Cookie header is never used for installation.
                found=value;
            }
        }
        return found;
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
    static boolean profileSupported(boolean multiple,String origin,String profile){
        return "legacy".equals(profile)?ServerAddress.OFFICIAL.equals(origin):multiple&&profile!=null&&profile.startsWith("phara-")&&ServerAddress.validId(profile.substring(6));
    }
}
