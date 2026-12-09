package persona.core.contracts.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Shared repository identity (`server/internal/repositorywire/identity.go`). */
@Serializable
data class RepositoryIdentity(
    val provider: String = "",
    @SerialName("instance_url") val instanceUrl: String = "",
    val path: String = "",
    @SerialName("canonical_url") val canonicalUrl: String = "",
)

/** A provider's display label for a link kind (`issue` / `pull_request` / extension kinds). */
@Serializable
data class RepositoryLinkKind(
    val kind: String = "",
    val label: String = "",
)

/** One repository provider (`GET /api/v1/assistant/repositories/providers`). */
@Serializable
data class RepositoryProvider(
    val id: String = "",
    val name: String = "",
    val builtin: Boolean = false,
    val hosts: List<String> = emptyList(),
    val state: String = "available",
    @SerialName("link_kinds") val linkKinds: List<RepositoryLinkKind> = emptyList(),
    val capabilities: List<String> = emptyList(),
)

/** Fallback built-in providers when an older hub returns 404 for `/repositories/providers`. */
val DefaultRepositoryProviders = listOf(
    RepositoryProvider(
        id = "github",
        name = "GitHub",
        builtin = true,
        hosts = listOf("github.com"),
        state = "available",
        linkKinds = listOf(
            RepositoryLinkKind("issue", "Issue"),
            RepositoryLinkKind("pull_request", "PR"),
        ),
    ),
    RepositoryProvider(
        id = "gitlab",
        name = "GitLab",
        builtin = true,
        hosts = listOf("gitlab.com"),
        state = "available",
        linkKinds = listOf(
            RepositoryLinkKind("issue", "Issue"),
            RepositoryLinkKind("pull_request", "MR"),
        ),
    ),
)

/** One bound repository in an assistant's catalog (`server/internal/assistant/repositories.go`). */
@Serializable
data class RepositoryBinding(
    val id: String = "",
    val provider: String = "",
    @SerialName("instance_url") val instanceUrl: String = "",
    val path: String = "",
    @SerialName("canonical_url") val canonicalUrl: String = "",
    val name: String = "",
    val aliases: List<String> = emptyList(),
    val purpose: String = "",
    @SerialName("clone_url") val cloneUrl: String? = null,
    @SerialName("provider_name") val providerName: String? = null,
    @SerialName("task_workflow") val taskWorkflow: String = "",
    @SerialName("verified_at") val verifiedAt: String? = null,
) {
    val identity: RepositoryIdentity
        get() = RepositoryIdentity(provider = provider, instanceUrl = instanceUrl, path = path, canonicalUrl = canonicalUrl)

    val displayName: String get() = name.ifBlank { path.substringAfterLast('/').ifBlank { path.ifBlank { canonicalUrl } } }
}

/** `GET /api/v1/assistant/repositories`. */
@Serializable
data class RepositoryCatalog(
    val manager: String = "",
    @SerialName("catalog_revision") val catalogRevision: Long = 0,
    val repositories: List<RepositoryBinding> = emptyList(),
)

/** Payload for `POST /preview`, `POST /repositories`, and `PUT /repositories/{id}` (`DisallowUnknownFields`). */
data class RepositoryInput(
    val url: String,
    val provider: String = "",
    val name: String = "",
    val aliases: List<String> = emptyList(),
    val purpose: String = "",
    val cloneUrl: String? = null,
    val taskWorkflow: String = "",
) {
    fun toJson(): JsonObject = buildJsonObject {
        put("url", url.trim())
        put("provider", provider.trim())
        put("name", name.trim())
        put("aliases", JsonArray(aliases.map { JsonPrimitive(it.trim()) }))
        put("purpose", purpose.trim())
        cloneUrl?.let { put("clone_url", it.trim()) }
        if (taskWorkflow.isNotBlank()) put("task_workflow", taskWorkflow.trim())
    }
}

/** `POST /api/v1/assistant/repositories/preview`. */
@Serializable
data class RepositoryPreview(
    val manager: String = "",
    val identity: RepositoryIdentity = RepositoryIdentity(),
    @SerialName("provider_name") val providerName: String? = null,
)

/** `DELETE /api/v1/assistant/repositories/{id}`. */
@Serializable
data class RepositoryRemoval(
    val manager: String = "",
    val receipt: String = "",
)

object RepositoryBounds {
    val TASK_WORKFLOWS = listOf("", "isolated", "shared_branch")
    const val REPOSITORY_NAME_MAX = 80
    const val REPOSITORY_PURPOSE_MAX = 500
    const val REPOSITORY_ALIASES_MAX = 10
    const val REPOSITORY_ALIAS_MAX = 80
}
