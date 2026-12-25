package games.friendlyfire.phara;

import java.net.URI;
import java.util.Locale;

/** A canonical HTTPS origin; never a general-purpose URL supplied by a guest. */
final class ServerAddress {
    static final String OFFICIAL = "https://phara.friendlyfire.games";
    static String canonical(String text) {
        if (text == null) throw new IllegalArgumentException("address required");
        String value=text.trim();
        if (value.length()>512 || value.isEmpty() || value.contains("\\") || value.contains("%")) throw new IllegalArgumentException("invalid address");
        if (!value.contains("://")) value="https://"+value;
        try {
            URI uri=new URI(value);
            String host=uri.getHost();
            String path=uri.getRawPath();
            int port=uri.getPort();
            if (!"https".equalsIgnoreCase(uri.getScheme()) || host==null || uri.getRawUserInfo()!=null || uri.getRawQuery()!=null || uri.getRawFragment()!=null ||
                    (path!=null&&!path.isEmpty()&&!"/".equals(path)) || port==0 || port>65535) throw new IllegalArgumentException("invalid address");
            // URI.getHost includes brackets for IPv6. Reject trailing dot aliases and ambiguous authority spelling.
            host=host.toLowerCase(Locale.ROOT);
            if(host.endsWith(".") || !uri.getRawAuthority().equalsIgnoreCase(host+(port<0?"":":"+port))) throw new IllegalArgumentException("invalid host");
            return "https://"+canonicalHost(host)+(port<0||port==443?"":":"+port);
        } catch(Exception error) { throw new IllegalArgumentException("invalid HTTPS address",error); }
    }
    private static String canonicalHost(String host) throws Exception {
        if(host.startsWith("[")) {
            String literal=host.substring(1,host.length()-1);
            if(!literal.matches("[0-9a-f:]+"))throw new IllegalArgumentException("invalid IPv6");
            // Numeric IPv6 literals do not resolve DNS; normalize both the configured and browser origin.
            byte[] bytes=java.net.InetAddress.getByName(literal).getAddress();
            if(bytes.length!=16)throw new IllegalArgumentException("invalid IPv6");
            int[] parts=new int[8];for(int i=0;i<8;i++)parts[i]=(bytes[2*i]&255)*256+(bytes[2*i+1]&255);
            int best=-1,length=1;
            for(int i=0;i<8;i++)if(parts[i]==0){int end=i;while(end<8&&parts[end]==0)end++;if(end-i>length){best=i;length=end-i;}i=end-1;}
            StringBuilder out=new StringBuilder("[");
            for(int i=0;i<8;i++){
                if(i==best){out.append("::");i+=length-1;continue;}
                if(out.length()>1&&out.charAt(out.length()-1)!=':')out.append(':');out.append(Integer.toHexString(parts[i]));
            }
            return out.append(']').toString();
        }
        // Chromium has unusual coercions for number-like hosts, including octal and short IPv4.
        String last=host.substring(host.lastIndexOf('.')+1);
        if(last.matches("[0-9]+|0x[0-9a-f]+")){
            String[] octets=host.split("\\.",-1);if(octets.length!=4)throw new IllegalArgumentException("ambiguous IPv4");
            for(String part:octets)if(!part.matches("0|[1-9][0-9]{0,2}")||Integer.parseInt(part)>255)throw new IllegalArgumentException("ambiguous IPv4");
        }
        return host;
    }
    static boolean sameOrigin(String expected,String url) {
        if (url==null || url.length()>8192 || url.contains("\\")) return false;
        try {
            URI uri=new URI(url);
            if (uri.getRawAuthority()==null) return false;
            return expected.equals(canonical(uri.getScheme()+"://"+uri.getRawAuthority()));
        } catch(Exception ignored) { return false; }
    }
    static String hostLabel(String origin) { return URI.create(origin).getRawAuthority(); }
    static boolean validId(String id) { return id!=null && id.matches("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"); }
}
