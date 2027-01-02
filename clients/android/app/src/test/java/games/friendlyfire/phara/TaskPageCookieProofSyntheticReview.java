package games.friendlyfire.phara;

import java.util.Arrays;
import java.util.List;


public final class TaskPageCookieProofSyntheticReview {
    private static void require(boolean value){if(!value)throw new AssertionError("cache-cookie-proof");}

    public static void main(String[] args){proof();System.out.println("PASS typed provider cookie metadata and exact native route");}
    static void proof(){
        String origin="https://cache.fixture.test:18443",tab="12345678-1234-1234-1234-123456789abc";
        String cookie="__Host-phara_session="+"A".repeat(43),other="__Host-phara_session="+"B".repeat(43);
        String attrs="; domain=cache.fixture.test; path=/; secure; httponly; samesite=strict";
        String info=cookie+attrs;
        require(cookie.equals(TaskPageCookieProof.current(origin,"other=1; "+cookie,List.of("other=1",info))));
        for(String bad:List.of(info.replace("domain=cache.fixture.test","domain=.cache.fixture.test"),
            info.replace("domain=cache.fixture.test","domain=foreign.fixture.test"),
            info.replace("; domain=cache.fixture.test",""),info.replace("; httponly",""),
            info.replace("; secure",""),info.replace("path=/","path=/api"),info.replace("samesite=strict","samesite=lax"),
            info+"; partitioned",info+"; domain=cache.fixture.test",info+"; secure",other+attrs,
            "__Host-phara_session"+attrs))require(TaskPageCookieProof.current(origin,cookie,List.of(bad))==null);
        require(TaskPageCookieProof.current(origin,cookie,List.of(info,info))==null);
        require(TaskPageCookieProof.current(origin,cookie+"; "+other,List.of(info))==null);
        require(TaskPageCookieProof.current(origin,cookie,List.of())==null);
        require(TaskPageCookieProof.current(origin,null,List.of(info))==null);
        require(TaskPageCookieProof.exactRoute(origin,tab,17,origin+"/?space=17&nativeInstance="+tab));
        require(TaskPageCookieProof.exactRoute(origin,tab,17,origin+"/?nativeInstance="+tab+"&space=17"));
        for(String bad:Arrays.asList(origin+"/?space=18&nativeInstance="+tab,
            origin+"/?space=17&nativeInstance="+tab+"&document=4",
            origin+"/?space=17&nativeInstance="+tab+"&service=system-console",
            origin+"/?space=17&space=17&nativeInstance="+tab,
            origin+"/?space=17&nativeInstance="+tab+"#fragment",
            origin.replace("18443","18444")+"/?space=17&nativeInstance="+tab))
            require(!TaskPageCookieProof.exactRoute(origin,tab,17,bad));
        require(!TaskPageLiveBroker.APPROVED);
    }
}