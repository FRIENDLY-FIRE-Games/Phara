import fs from "node:fs";
import {fileURLToPath} from "node:url";
export function fixtureCaddyConfig(config) {
    if (!config.startsWith("{\n") || (config.match(/\{\$PHARA_SITE\} \{/g)||[]).length!==1)
        throw Error("unexpected original Caddyfile structure");
    const global = `{
    servers :443 {
        protocols h1 h2
        listener_wrappers {
            proxy_protocol {
                timeout 2s
                allow 10.77.88.5/32
                fallback_policy reject
            }
            tls
        }
    }
    auto_https disable_redirects
`;
    const base=config.replace(/^\{\n/,global).replace("{$PHARA_SITE} {","(fixture_routes) {");
    return base+`
http://127.0.0.1 {
    import fixture_routes
}
https://app.fixture.invalid {
    tls /etc/caddy/app.crt /etc/caddy/app.key
    handle /__fixture_proxy_ip {
        respond "{http.request.remote.host}" 200
    }
    handle {
        import fixture_routes
    }
}
`;
}
if (process.argv[1]===fileURLToPath(import.meta.url)) {
    if(process.argv.length!==2) throw Error("no args");
    process.stdout.write(fixtureCaddyConfig(fs.readFileSync("deploy/Caddyfile.messenger","utf8").replace(/\r\n/g,"\n")));
}
