package games.friendlyfire.phara;

import org.junit.Test;

public final class VoiceNativeAuthorizationTest {
    @Test public void actualRegularMicrophoneProofContract(){VoiceNativeAuthorizationSyntheticReview.proof();}
    @Test public void existingConsentScopeUsesExactLeaseContract(){
        VoiceMediaAdmission.Scope scope=new VoiceMediaAdmission.Scope(VoiceNativeAuthorizationSyntheticReview.ORIGIN,
            VoiceNativeAuthorizationSyntheticReview.TAB,4,7,VoiceNativeAuthorizationSyntheticReview.ROOM,
            VoiceNativeAuthorizationSyntheticReview.SESSION,VoiceNativeAuthorizationSyntheticReview.CLIENT);
        VoiceNativeAuthorizationSyntheticReview.exact(scope);
    }
}