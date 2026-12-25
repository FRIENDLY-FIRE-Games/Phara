package games.friendlyfire.phara;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.io.RandomAccessFile;
import java.net.HttpURLConnection;
import java.security.MessageDigest;
import java.util.concurrent.TimeUnit;
import java.util.function.LongConsumer;

/** An authenticated, version-pinned stream. Retain bytes only within this install attempt. */
final class ResumableDownload {
    static final int ATTEMPTS=4;
    static final long TOTAL_MS=2*60*60*1000L;
    interface Connection { HttpURLConnection open(long offset) throws Exception; }
    interface Check { void valid() throws Exception; }
    private static final class InterruptedTransfer extends Exception {
        InterruptedTransfer(Throwable cause){super("download-interrupted",cause);}
        InterruptedTransfer(){super("download-interrupted");}
    }
    static void copy(ReleaseVerifier release, File file, Connection connection, Check check,
                    LongConsumer progress, LongConsumer retrying, Runnable verifying) throws Exception {
        copy(release,file,connection,check,progress,retrying,verifying,ATTEMPTS,TOTAL_MS,1000);
    }
    static void copy(ReleaseVerifier release, File file, Connection connection, Check check,
                    LongConsumer progress, LongConsumer retrying, Runnable verifying,
                    int attempts,long totalMs,long backoffMs) throws Exception {
        final long started=System.nanoTime(), budget=TimeUnit.MILLISECONDS.toNanos(totalMs);
        long size=0;
        MessageDigest sha=MessageDigest.getInstance("SHA-256");
        byte[] buffer=new byte[64*1024];
        boolean complete=false;
        try(RandomAccessFile output=new RandomAccessFile(file,"rw")) {
            output.setLength(0);progress.accept(0);
            for(int attempt=1;attempt<=attempts;attempt++) {
                checkTransfer(check,started,budget);
                if(attempt>1){retrying.accept(size);Thread.sleep(backoffMs*(1L<<(attempt-2)));checkTransfer(check,started,budget);}
                HttpURLConnection conn=null;
                try {
                    int status;
                    try {conn=connection.open(size);status=conn.getResponseCode();}
                    catch(IOException error){throw new InterruptedTransfer(error);}
                    if(status==401||status==403)throw new SecurityException("session-expired");
                    if(status==404||status==410)throw new SecurityException("release-unavailable");
                    if(status==408||status==429||status>=500)throw new InterruptedTransfer();
                    String encoding=conn.getHeaderField("Content-Encoding");
                    if(encoding!=null&&!encoding.equalsIgnoreCase("identity"))throw new SecurityException("invalid-download-encoding");
                    boolean restart=size>0&&status==200;
                    String range=conn.getHeaderField("Content-Range");
                    if(status==206){
                        if(size==0||!("bytes "+size+"-"+(release.size-1)+"/"+release.size).equals(range))throw new SecurityException("invalid-download-range");
                    }else if(status!=200||range!=null)throw new SecurityException("invalid-download-range");
                    long remaining=restart?release.size:release.size-size;
                    String length=conn.getHeaderField("Content-Length");
                    if(length!=null){
                        try {if(!length.matches("[0-9]+")||Long.parseLong(length)!=remaining)throw new SecurityException("invalid-size");}
                        catch(NumberFormatException error){throw new SecurityException("invalid-size");}
                    }
                    if(restart){output.setLength(0);output.seek(0);size=0;sha=MessageDigest.getInstance("SHA-256");progress.accept(0);}
                    InputStream raw;
                    try{raw=conn.getInputStream();}catch(IOException error){throw new InterruptedTransfer(error);}
                    try { InputStream input=raw;
                        while(true){
                            int n;
                            try{n=input.read(buffer);}catch(IOException error){throw new InterruptedTransfer(error);}
                            checkTransfer(check,started,budget);
                            if(n<0)break;
                            if(n==0)continue;
                            if(size+n>release.size)throw new SecurityException("invalid-size");
                            output.write(buffer,0,n);sha.update(buffer,0,n);size+=n;progress.accept(size);
                        }
                    }finally{try{raw.close();}catch(IOException ignored){}}
                    if(size!=release.size)throw new InterruptedTransfer();
                    break;
                }catch(InterruptedTransfer error){
                    checkTransfer(check,started,budget);
                    if(size==release.size)break;
                    if(attempt==attempts)throw new IOException("download-retries-exhausted",error);
                }finally{if(conn!=null)conn.disconnect();}
            }
            checkTransfer(check,started,budget);verifying.run();release.verifyDigest(size,sha.digest());complete=true;
        }finally{if(!complete)file.delete();}
    }
    private static void checkTransfer(Check check,long started,long budget) throws Exception {
        if(Thread.currentThread().isInterrupted())throw new InterruptedException("download-cancelled");
        check.valid();if(System.nanoTime()-started>=budget)throw new IOException("download-timeout");
    }
}