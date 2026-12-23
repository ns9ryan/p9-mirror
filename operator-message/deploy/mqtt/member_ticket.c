// Mosquitto 2.0 专用会员插件。所有回调在 Broker 事件循环执行，不访问数据库或 Redis。
#include <mosquitto.h>
#include <mosquitto_plugin.h>
#include <openssl/crypto.h>
#include <openssl/hmac.h>
#include <openssl/rand.h>
#include <cjson/cJSON.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#define HASH_NONFATAL_OOM 1
#include <uthash.h>
#include <utlist.h>

#define CONTROL "$CONTROL/member-ticket/v1"
#define RESPONSE CONTROL "/response"
#define MAX_TTL 3600 // 单份凭据的最长有效秒数，也用于确定退出标记的保留时间。
#define SLOTS (MAX_TTL + 1) // 每秒一个到期槽，额外一槽区分当前秒和最远期限。
#define HEX "0123456789abcdef"

static char secret[65], epoch[33];
static time_t previous; // 上次处理到的 Unix 秒，用于补处理两次回调间跨过的槽。

// 一个登录可以有多个页面。只保留签名有效期内的连接编号和退出标记。
struct session;
struct entry {
    char id[44]; // 签名绑定的连接编号，空串表示退出标记。
    const struct mosquitto *client; // 仅比较连接身份，区分同编号重连前后的断开回调。
    time_t expiry; // 凭据或退出标记的到期 Unix 秒。
    struct session *owner; // 按登录查找所有页面时所属的会话。
    struct entry *prev, *next; // 同一登录下的页面和退出标记。
    struct entry *earlier, *later; // 同一到期槽内的记录。
};
struct session {
    char name[65]; // API 用登录摘要计算的会话签名。
    struct entry *clients;
    bool revoked; // 置位后拒绝该登录的凭据重连和消息下发。
    UT_hash_handle hh;
};
static struct session *sessions;
static struct entry *deadlines[SLOTS];

// 取固定长度的小写十六进制，不记录密钥和签名。
static void encode(char *out, const unsigned char *bytes, size_t length)
{
    for (size_t pos = 0; pos < length; pos++) {
        out[2*pos] = HEX[bytes[pos] >> 4];
        out[2*pos+1] = HEX[bytes[pos] & 15];
    }
    out[2*length] = 0;
}

// 与 API 使用相同的密钥文本计算 HMAC-SHA256，输出 64 位小写十六进制。
static bool sign_text(const char *input, char out[65])
{
    unsigned char digest[32];
    if (!HMAC(EVP_sha256(), secret, 64, (const unsigned char *)input, strlen(input), digest, NULL)) {
        return false;
    }
    encode(out, digest, sizeof(digest));
    return true;
}

// 按会话索引支持立即退出。断线重连沿用同一凭据时不重复登记。
static struct session *get_session(const char *name)
{
    struct session *owner;
    HASH_FIND_STR(sessions, name, owner);
    if (owner) return owner;
    owner = calloc(1, sizeof(*owner));
    if (!owner) return NULL;
    strcpy(owner->name, name);
    HASH_ADD_STR(sessions, name, owner);
    if (!owner->hh.tbl) {
        free(owner);
        return NULL;
    }
    return owner;
}

// 同时从会话和到期槽摘除记录，最后一条移除后释放对应会话。
static void forget(struct entry *item)
{
    struct session *owner = item->owner;
    DL_DELETE(owner->clients, item);
    DL_DELETE2(deadlines[item->expiry % SLOTS], item, earlier, later);
    free(item);
    if (!owner->clients) {
        HASH_DEL(sessions, owner);
        free(owner);
    }
}

// 空连接编号表示退出标记，保留至此前签发的所有短期凭据必然到期。
static bool remember(const char *session, const char *id, time_t expiry, const struct mosquitto *client)
{
    struct entry *item = calloc(1, sizeof(*item));
    if (!item) return false;
    struct session *owner = get_session(session);
    if (!owner || owner->revoked) {
        free(item);
        return owner && !id[0];
    }
    struct entry *current;
    DL_FOREACH(owner->clients, current) {
        if (!strcmp(current->id, id)) {
            current->client = client; // 同一凭据重连只替换连接引用，不延长有效期。
            free(item);
            return true;
        }
    }
    strcpy(item->id, id);
    item->client = client;
    item->expiry = expiry;
    item->owner = owner;
    // 同一条记录同时参与按登录踢线和按时间过期，断开时统一由 forget 回收。
    DL_PREPEND(owner->clients, item);
    DL_PREPEND2(deadlines[expiry % SLOTS], item, earlier, later);
    return true;
}

// 正常断开立即释放。重连时旧连接的延迟回调不能删除同编号的新连接。
static int disconnected(int event, void *data, void *unused)
{
    struct mosquitto_evt_disconnect *notice = data;
    const char *name = mosquitto_client_username(notice->client);
    if (!name || strncmp(name, "mt1:", 4)) return MOSQ_ERR_SUCCESS;
    const char *suffix = strrchr(name, ':');
    if (!suffix || strlen(suffix + 1) != 64) return MOSQ_ERR_SUCCESS;
    struct session *owner;
    HASH_FIND_STR(sessions, suffix + 1, owner);
    if (!owner) return MOSQ_ERR_SUCCESS;
    struct entry *item;
    DL_FOREACH(owner->clients, item) {
        if (item->client == notice->client) {
            forget(item);
            break;
        }
    }
    return MOSQ_ERR_SUCCESS;
}

// 踢线可能同步触发断线回调，先解除指针关联，避免释放两次。
static bool kick(struct entry *item)
{
    item->client = NULL;
    int result = mosquitto_kick_client_by_clientid(item->id, false);
    if (result != MOSQ_ERR_SUCCESS && result != MOSQ_ERR_NOT_FOUND) return false;
    forget(item);
    return true;
}

// 单次退出按登录标识清理全部页面，不遍历其他会员；重复退出保持幂等。
static bool revoke(const char *session)
{
    // 先登记退出标记，即使当前没有在线页面，也要阻止尚未到期的旧凭据重连。
    if (!remember(session, "", time(NULL) + MAX_TTL, NULL)) return false;
    struct session *owner;
    HASH_FIND_STR(sessions, session, owner);
    if (!owner) return false;
    owner->revoked = true; // 先拒绝后续访问，再逐个断开已有连接。
    struct entry *item, *next;
    DL_FOREACH_SAFE(owner->clients, item, next) {
        if (item->id[0] && !kick(item)) return false;
    }
    return true;
}

// 每秒仅处理当前到期槽。系统时钟向前跳跃时最多检查一轮，到期判断仍使用绝对时间。
static int tick(int event, void *data, void *unused)
{
    time_t now = time(NULL); // 按 Broker 当前 Unix 秒判断是否到期。
    if (now < previous || now - previous > SLOTS) previous = now - SLOTS;
    while (previous < now) {
        previous++;
        struct entry *item, *next;
        DL_FOREACH_SAFE2(deadlines[previous % SLOTS], item, next, later) {
            if (item->expiry > now) continue;
            if (item->id[0]) {
                kick(item); // 断开到期页面，踢线失败时仍由权限检查拒绝投递。
            } else {
                forget(item); // 退出标记已覆盖旧凭据的最长有效期。
            }
        }
    }
    return MOSQ_ERR_SUCCESS;
}

struct ticket {
    char site[65]; // 签发时的分站编码。
    char member[20]; // 会员 ID 的十进制文本，用于拼接个人主题。
    char session[65]; // 同一登录各页面共用的撤销标识。
    long long expiry; // 签发端指定的到期 Unix 秒。
};

// 仅解析签发端的固定字段，拒绝过期、撤销和超长有效期。
static bool parse_ticket(const char *name, struct ticket *value)
{
    int end = 0;
    int count = sscanf(name, "mt1:%64[a-zA-Z0-9_-]:%19[0-9]:%12lld:%64[0-9a-f]%n",
        value->site, value->member, &value->expiry, value->session, &end);
    time_t now = time(NULL); // 用 Broker 时钟核对到期时间及有效期上限。
    if (count != 4 || !end || name[end] || strlen(value->session) != 64) return false;
    if (value->expiry <= now || value->expiry > now + MAX_TTL) return false;
    struct session *owner;
    HASH_FIND_STR(sessions, value->session, owner);
    return !owner || !owner->revoked;
}

// 服务账号仍由原动态安全插件认证。旧会员账号在签名模式下停用。
static int authenticate(int event, void *data, void *unused)
{
    struct mosquitto_evt_basic_auth *auth = data;
    const char *name = auth->username;
    if (!name || !strncmp(name, "member-session_", 15)) return MOSQ_ERR_AUTH;
    if (strncmp(name, "mt1:", 4)) return MOSQ_ERR_PLUGIN_DEFER;
    const char *id = mosquitto_client_id(auth->client);
    if (!id || strlen(id) != 43 || strncmp(id, "member-", 7)) return MOSQ_ERR_AUTH;
    if (!auth->password || strlen(auth->password) != 64 || strlen(name) > 180) return MOSQ_ERR_AUTH;
    // 要求清洁会话，避免重连时沿用历史订阅。
    if (!mosquitto_client_clean_session(auth->client)) return MOSQ_ERR_AUTH;
    char input[280], expected[65];
    // 按 API 的字段顺序重算签名，绑定本次插件启动标识、订阅身份和连接编号。
    snprintf(input, sizeof(input), "ticket:%s:%s:%s", epoch, name, id);
    if (!sign_text(input, expected) || CRYPTO_memcmp(expected, auth->password, 64)) return MOSQ_ERR_AUTH;
    struct ticket value;
    if (!parse_ticket(name, &value)) return MOSQ_ERR_AUTH;
    // 验签和会话检查通过后才登记连接，登记失败拒绝登录。
    return remember(value.session, id, value.expiry, auth->client) ? MOSQ_ERR_SUCCESS : MOSQ_ERR_AUTH;
}

// 订阅和实际下发分别核对个人主题；会员不能发布消息或订阅通配主题。
static int authorize(int event, void *data, void *unused)
{
    struct mosquitto_evt_acl_check *check = data;
    const char *name = mosquitto_client_username(check->client);
    if (!name || !check->topic) return MOSQ_ERR_ACL_DENIED;
    // 管理账号只可发送控制命令并读取相应的回复主题。
    if (!strcmp(name, "svc-member-control")) {
        if (!strcmp(check->topic, CONTROL) && check->access == MOSQ_ACL_WRITE) return MOSQ_ERR_SUCCESS;
        if (!strcmp(check->topic, RESPONSE) && check->access != MOSQ_ACL_WRITE) return MOSQ_ERR_SUCCESS;
        return MOSQ_ERR_ACL_DENIED;
    }
    if (strncmp(name, "mt1:", 4)) return MOSQ_ERR_PLUGIN_DEFER;
    if (check->access == MOSQ_ACL_WRITE) return MOSQ_ERR_ACL_DENIED;
    struct ticket value;
    if (!parse_ticket(name, &value)) return MOSQ_ERR_ACL_DENIED;
    // 从已认证身份还原个人主题，订阅与消息投递均须完整匹配。
    char topic[120];
    snprintf(topic, sizeof(topic), "notice/partner/%s/member/%s", value.site, value.member);
    return !strcmp(topic, check->topic) ? MOSQ_ERR_SUCCESS : MOSQ_ERR_ACL_DENIED;
}

// 管理连接复用现有命令编号。重启产生新epoch，重启前的凭据和撤销记录同时失效。
static int control(int event, void *data, void *unused)
{
    struct mosquitto_evt_control *request = data;
    const char *user = mosquitto_client_username(request->client);
    if (!user || strcmp(user, "svc-member-control") || request->payloadlen > 1024) return MOSQ_ERR_ACL_DENIED;
    cJSON *root = cJSON_ParseWithLength(request->payload, request->payloadlen);
    cJSON *cmd = cJSON_GetArrayItem(cJSON_GetObjectItem(root, "commands"), 0);
    char *action = cJSON_GetStringValue(cJSON_GetObjectItem(cmd, "command"));
    char *id = cJSON_GetStringValue(cJSON_GetObjectItem(cmd, "correlationData"));
    char *session = cJSON_GetStringValue(cJSON_GetObjectItem(cmd, "session"));
    int result = MOSQ_ERR_INVAL;
    char challenge[48], proof[65], reply[320];
    // 核对管理命令编号，只有握手或撤销成功才发送业务回执。
    if (!action || !id || strlen(id) != 36 || strspn(id, HEX "-") != 36) goto done;
    if (!strcmp(action, "revoke")) {
        if (!session || strlen(session) != 64 || strspn(session, HEX) != 64 || !revoke(session)) goto done;
    } else if (strcmp(action, "hello")) {
        goto done;
    }
    // 回传启动标识和配对证明，API 按原命令编号识别本实例的回复。
    snprintf(challenge, sizeof(challenge), "hello:%s", epoch);
    if (!sign_text(challenge, proof)) goto done;
    int length = snprintf(reply, sizeof(reply),
        "{\"responses\":[{\"command\":\"%s\",\"correlationData\":\"%s\","
        "\"data\":{\"epoch\":\"%s\",\"proof\":\"%s\"}}]}", action, id, epoch, proof);
    result = mosquitto_broker_publish_copy(NULL, RESPONSE, length, reply, 1, false, NULL);
done:
    cJSON_Delete(root);
    return result;
}

// 与 Broker 协商插件接口版本，不支持当前版本时拒绝加载。
int mosquitto_plugin_version(int count, const int *versions)
{
    for (int index = 0; index < count; index++) {
        if (versions[index] == MOSQ_PLUGIN_VERSION) return MOSQ_PLUGIN_VERSION;
    }
    return -1;
}

// 只在专用联调 Broker 加载，缺少配对密钥或任一回调注册失败则拒绝启动。
int mosquitto_plugin_init(mosquitto_plugin_id_t *plugin, void **userdata, struct mosquitto_opt *options, int count)
{
    unsigned char nonce[16];
    if (count != 1 || strcmp(options[0].key, "signing_key")) return MOSQ_ERR_INVAL;
    const char *key = options[0].value;
    if (!key || strlen(key) != 64 || strspn(key, HEX) != 64) return MOSQ_ERR_INVAL;
    memcpy(secret, key, 64);
    // 每次加载重新生成启动标识，前一次加载期间签发的凭据随之失效。
    if (RAND_bytes(nonce, sizeof(nonce)) != 1) return MOSQ_ERR_INVAL;
    encode(epoch, nonce, sizeof(nonce));
    previous = time(NULL); // 从插件加载时刻开始推进到期槽。
    if (mosquitto_callback_register(plugin, MOSQ_EVT_BASIC_AUTH, authenticate, NULL, NULL)) return MOSQ_ERR_INVAL;
    if (mosquitto_callback_register(plugin, MOSQ_EVT_ACL_CHECK, authorize, NULL, NULL)) return MOSQ_ERR_INVAL;
    if (mosquitto_callback_register(plugin, MOSQ_EVT_DISCONNECT, disconnected, NULL, NULL)) return MOSQ_ERR_INVAL;
    if (mosquitto_callback_register(plugin, MOSQ_EVT_CONTROL, control, CONTROL, NULL)) return MOSQ_ERR_INVAL;
    return mosquitto_callback_register(plugin, MOSQ_EVT_TICK, tick, NULL, NULL);
}

// 卸载时释放全部连接索引和退出标记，清除内存中的密钥副本。
int mosquitto_plugin_cleanup(void *userdata, struct mosquitto_opt *options, int count)
{
    for (int slot = 0; slot < SLOTS; slot++) {
        while (deadlines[slot]) forget(deadlines[slot]);
    }
    OPENSSL_cleanse(secret, sizeof(secret));
    return MOSQ_ERR_SUCCESS;
}
