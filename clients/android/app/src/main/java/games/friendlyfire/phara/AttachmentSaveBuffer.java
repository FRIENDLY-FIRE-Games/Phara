package games.friendlyfire.phara;

import java.nio.charset.StandardCharsets;
import java.util.Arrays;
import java.util.Base64;
import java.util.Locale;

/** Bounded, ordered transfer. No writes or paths are accepted by this protocol. */
final class AttachmentSaveBuffer {
    static final int MAX_BYTES=5*1024*1024,CHUNK=32*1024;
    static boolean filename(String name){
        if(name==null||name.isEmpty()||name.getBytes(StandardCharsets.UTF_8).length>192||name.endsWith(".")||!name.trim().equals(name))return false;
        for(int i=0;i<name.length();){int cp=name.codePointAt(i);i+=Character.charCount(cp);int type=Character.getType(cp);
            if(cp>=0xd800&&cp<=0xdfff||type==Character.CONTROL||type==Character.FORMAT||"/\\:<>|?*\"".indexOf(cp)>=0)return false;}
        if(Character.isWhitespace(name.codePointAt(0))||Character.isSpaceChar(name.codePointAt(0))||Character.isWhitespace(name.codePointBefore(name.length()))||Character.isSpaceChar(name.codePointBefore(name.length())))return false;
        String base=name.split("\\.",2)[0].trim().toUpperCase(Locale.ROOT);
        return !base.matches("CON|PRN|AUX|NUL|COM[1-9\u00b9\u00b2\u00b3]|LPT[1-9\u00b9\u00b2\u00b3]");
    }
    private byte[] bytes;private int used;private boolean finished;
    AttachmentSaveBuffer(int size){if(size<1||size>MAX_BYTES)throw new IllegalArgumentException();bytes=new byte[size];}
    synchronized boolean append(int offset,String encoded){
        if(bytes==null||finished||offset!=used||encoded==null||encoded.length()>((CHUNK+2)/3)*4)return false;
        byte[] part;try{part=Base64.getDecoder().decode(encoded);}catch(IllegalArgumentException e){return false;}
        try{int length=Math.min(CHUNK,bytes.length-used);if(length<=0||part.length!=length||!Base64.getEncoder().encodeToString(part).equals(encoded))return false;System.arraycopy(part,0,bytes,used,length);used+=length;return true;}finally{Arrays.fill(part,(byte)0);}
    }
    synchronized byte[] finish(){if(bytes==null||finished||used!=bytes.length)return null;finished=true;byte[] result=bytes;bytes=null;return result;}
    synchronized void clear(){if(bytes!=null)Arrays.fill(bytes,(byte)0);bytes=null;finished=true;used=0;}
}
