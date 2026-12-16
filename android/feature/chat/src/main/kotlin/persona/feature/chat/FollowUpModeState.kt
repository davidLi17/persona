package persona.feature.chat

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.onStart
import persona.core.contracts.AssistantSettingsEvent
import persona.core.contracts.api.AssistantManagement
import persona.core.contracts.api.ConnectionState
import persona.core.contracts.api.HubConnection

/** No local preference. Null leaves delivery to the hub, including interject_background. */
@Composable
internal fun rememberFollowUpSteer(
    api: AssistantManagement?, hub: HubConnection?, connection: ConnectionState?, manager: String?, supported: Boolean,
): Boolean? {
    var steer by remember(api, hub, manager, supported) { mutableStateOf<Boolean?>(null) }
    LaunchedEffect(api, hub, connection, manager, supported) {
        if (!supported || api == null || (connection != null && connection != ConnectionState.Online)) return@LaunchedEffect
        suspend fun reload() {
            steer = try {
                val profile = api.forManager(manager).config()
                if (manager != null && profile.manager != null && manager != profile.manager) null else when (profile.followUpMode) {
                    "queue" -> false
                    "steer" -> true
                    else -> null
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
        }
        if (hub == null) reload()
        else hub.events.filter { it is AssistantSettingsEvent }.onStart { emit(AssistantSettingsEvent) }.collectLatest { reload() }
    }
    return steer
}
