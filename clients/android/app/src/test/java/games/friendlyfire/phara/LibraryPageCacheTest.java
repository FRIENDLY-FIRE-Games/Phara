package games.friendlyfire.phara;
import org.junit.Test;
import org.junit.Rule;
import org.junit.rules.TemporaryFolder;
public final class LibraryPageCacheTest {
    @Rule public TemporaryFolder temp=new TemporaryFolder();
    @Test public void actualSyntheticCryptoAndLiveRepresentation() throws Exception {LibraryPageCacheSyntheticReview.run(temp.newFolder().toPath());}
}
