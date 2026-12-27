package games.friendlyfire.phara;

import android.content.SharedPreferences;
import org.json.JSONArray;
import org.json.JSONObject;
import java.util.ArrayList;
import java.util.HashSet;
import java.util.UUID;

/** Small atomic metadata registry; credentials live exclusively in WebView profiles. */
final class NativeRegistry {
    static final String LEGACY="legacy";
    static final int MAX_SERVERS=16,MAX_TABS=8;
    static final class Tab {
        final String id;
        long spaceId;
        String title="Новая вкладка",emoji="";
        boolean directory,launcher,messenger,console;
        Tab(String id) {this.id=id;}
        String route() { return NativeProtocol.tabRoute(id,spaceId,directory,launcher,messenger,console); }
    }
    static final class Server {
        final String id,origin,profile;
        String label,activeTab;
        final ArrayList<Tab> tabs=new ArrayList<>();
        Server(String id,String origin,String label,String profile) {this.id=id;this.origin=origin;this.label=label;this.profile=profile;}
        Tab tab(String id) {for(Tab t:tabs)if(t.id.equals(id))return t;return null;}
        Tab addTab(boolean directory) {
            if(tabs.size()>=MAX_TABS)return null;
            Tab tab=new Tab(UUID.randomUUID().toString());tab.directory=directory;tab.launcher=directory;if(directory)tab.title="Приложения";tabs.add(tab);activeTab=tab.id;return tab;
        }
        void clearDisplay(Tab except){for(Tab t:tabs)if(t!=except){t.title="Вход";t.emoji="";}}
        Tab selected() {
            Tab tab=tab(activeTab);if(tab!=null)return tab;
            if(tabs.isEmpty())return addTab(false);
            tab=tabs.get(0);activeTab=tab.id;return tab;
        }
    }
    private final SharedPreferences preferences;
    final ArrayList<Server> servers=new ArrayList<>();
    final HashSet<String> deletePending=new HashSet<>();
    String active;
    boolean legacyClearPending;
    NativeRegistry(SharedPreferences preferences,boolean existingLegacy) {
        this.preferences=preferences;
        if(!preferences.contains("registry")) {
            if(existingLegacy)add(ServerAddress.OFFICIAL,"FRIENDLY FIRE Games",true);
            save();return;
        }
        try {
            JSONObject root=new JSONObject(preferences.getString("registry","{}"));
            if(root.optInt("schemaVersion")!=1)throw new IllegalArgumentException();
            legacyClearPending=root.optBoolean("legacyClearPending",false);
            HashSet<String> origins=new HashSet<>(),ids=new HashSet<>(),profiles=new HashSet<>();
            JSONArray list=root.getJSONArray("servers");
            if(list.length()>MAX_SERVERS)throw new IllegalArgumentException();
            for(int i=0;i<list.length();i++) {
                JSONObject row=list.getJSONObject(i);
                String id=row.getString("id"),origin=ServerAddress.canonical(row.getString("origin")),profile=row.getString("profile");
                if(!ServerAddress.validId(id)||!origins.add(origin)||!ids.add(id)||!profiles.add(profile)||
                        !(LEGACY.equals(profile)?ServerAddress.OFFICIAL.equals(origin):profile.equals("phara-"+id)))throw new IllegalArgumentException();
                Server server=new Server(id,origin,ServerProbe.label(row.optString("label"),ServerAddress.hostLabel(origin)),profile);
                JSONArray tabs=row.getJSONArray("tabs");
                if(tabs.length()>MAX_TABS)throw new IllegalArgumentException();
                for(int j=0;j<tabs.length();j++) {
                    JSONObject item=tabs.getJSONObject(j);String tabId=item.getString("id");
                    if(!ServerAddress.validId(tabId)||!ids.add(tabId))throw new IllegalArgumentException();
                    Tab tab=new Tab(tabId);tab.spaceId=Math.max(0,item.optLong("spaceId",0));
                    tab.title=ServerProbe.label(item.optString("title"),"Новая вкладка");tab.emoji=boundedEmoji(item.optString("emoji"));
                    tab.directory=item.optBoolean("directory");tab.launcher="launcher".equals(item.optString("service"));tab.messenger="messenger".equals(item.optString("service"));tab.console="system-console".equals(item.optString("service"));if(tab.console){tab.spaceId=0;tab.title="Системная консоль";tab.emoji="";}if(tab.messenger){tab.spaceId=0;tab.title="Мессенджер";tab.emoji="";}if(tab.launcher){tab.spaceId=0;tab.title="Приложения";tab.emoji="";}server.tabs.add(tab);
                }
                server.activeTab=row.optString("activeTab");server.selected();servers.add(server);
            }
            active=root.optString("active");if(server(active)==null)active=servers.isEmpty()?null:servers.get(0).id;
            JSONArray pending=root.optJSONArray("deletePending");
            if(pending!=null)for(int i=0;i<pending.length();i++) {
                String profile=pending.optString(i);if(profile.startsWith("phara-")&&ServerAddress.validId(profile.substring(6))&&!profiles.contains(profile))deletePending.add(profile);
            }
        } catch(Exception corrupt) {
            // Fail closed; do not attach existing profiles to unverified origins.
            servers.clear();active=null;deletePending.clear();
        }
    }
    static String boundedEmoji(String value) {return value!=null&&value.length()<=64? value.replaceAll("[\\p{Cntrl}]", ""):"";}
    Server server(String id) {for(Server s:servers)if(s.id.equals(id))return s;return null;}
    Server origin(String origin) {for(Server s:servers)if(s.origin.equals(origin))return s;return null;}
    Server add(String origin,String label,boolean legacy) {
        if(servers.size()>=MAX_SERVERS||origin(origin)!=null)return null;
        if(legacy&&(legacyClearPending||!ServerAddress.OFFICIAL.equals(origin)))throw new IllegalArgumentException();
        String id=UUID.randomUUID().toString();
        Server s=new Server(id,origin,label,legacy?LEGACY:"phara-"+id);s.addTab(false);servers.add(s);active=id;return s;
    }
    boolean save() {
        try {
            JSONArray array=new JSONArray();
            for(Server s:servers) {
                JSONArray tabs=new JSONArray();
                for(Tab t:s.tabs)tabs.put(new JSONObject().put("id",t.id).put("spaceId",t.spaceId).put("title",t.title).put("emoji",t.emoji).put("directory",t.directory).put("service",t.console?"system-console":t.messenger?"messenger":t.launcher?"launcher":"workspace"));
                array.put(new JSONObject().put("id",s.id).put("origin",s.origin).put("profile",s.profile).put("label",s.label).put("activeTab",s.activeTab).put("tabs",tabs));
            }
            JSONObject data=new JSONObject().put("schemaVersion",1).put("servers",array).put("active",active).put("deletePending",new JSONArray(deletePending)).put("legacyClearPending",legacyClearPending);
            return preferences.edit().putString("registry",data.toString()).commit();
        } catch(Exception error) {return false;}
    }
}
