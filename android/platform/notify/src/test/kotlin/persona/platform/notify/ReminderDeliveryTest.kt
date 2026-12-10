package persona.platform.notify

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test
import persona.core.contracts.*
import persona.core.contracts.api.*
import java.io.IOException

class ReminderDeliveryTest {
    private val reminder = NotifyEvent("assistant", "machine", "conversation", title = "Reminder", body = "Ready")
    private val sessions = object : SessionsRepository {
        override val machines = MutableStateFlow<List<Machine>>(emptyList())
        override val sessions = MutableStateFlow<List<Session>>(emptyList())
        override suspend fun refresh() = Unit
    }
    private val interactions = object : InteractionCenter {
        override val pending = MutableStateFlow<List<Interaction>>(emptyList())
        override suspend fun refresh() = Unit
        override suspend fun resolve(id: String, resolution: Resolution) = Unit
    }

    private fun delivery(posted: MutableList<NotifyEvent>, preferences: suspend () -> DeviceNotificationPreferences?) =
        NotificationDelivery(interactions, sessions, { false }, { _, _, _ -> fail("Not a request") },
            { posted += it }, {}, preferences)

    @Test fun preferencesBecomingReadyRetainTheAcceptedReminder() = runTest {
        var reads = 0
        val posted = mutableListOf<NotifyEvent>()
        delivery(posted) { if (++reads == 1) null else DeviceNotificationPreferences() }.accept(reminder)
        assertEquals(2, reads)
        assertEquals(listOf(reminder), posted)
    }

    @Test fun aTemporaryHttpFailureRetainsTheAcceptedReminder() = runTest {
        var reads = 0
        val posted = mutableListOf<NotifyEvent>()
        delivery(posted) {
            if (++reads == 1) throw IOException("Temporary disconnect")
            DeviceNotificationPreferences()
        }.accept(reminder)
        assertEquals(2, reads)
        assertEquals(listOf(reminder), posted)
    }

    @Test fun aTimedOutRefreshRetainsTheAcceptedReminder() = runTest {
        var reads = 0
        val posted = mutableListOf<NotifyEvent>()
        delivery(posted) {
            if (++reads == 1) delay(8_001)
            DeviceNotificationPreferences()
        }.accept(reminder)
        assertEquals(2, reads)
        assertEquals(listOf(reminder), posted)
    }

    @Test fun unavailablePreferencesHaveABoundedRetryBudget() = runTest {
        var reads = 0
        val posted = mutableListOf<NotifyEvent>()
        delivery(posted) { reads++; null }.accept(reminder)
        assertEquals(3, reads)
        assertTrue(posted.isEmpty())
    }

    @Test fun cancellationIsNeverRetried() = runTest {
        var reads = 0
        val posted = mutableListOf<NotifyEvent>()
        try {
            delivery(posted) { reads++; throw CancellationException("Pairing changed") }.accept(reminder)
            fail("Cancellation must reach the service")
        } catch (_: CancellationException) { }
        assertEquals(1, reads)
        assertTrue(posted.isEmpty())
    }

    @Test fun successfulPostingReceivesTheExactRefreshedPreferences() = runTest {
        val settings = DeviceNotificationPreferences(input = false, lockDetails = false)
        val posted = mutableListOf<Pair<NotifyEvent, DeviceNotificationPreferences>>()
        NotificationDelivery(interactions, sessions, { false }, { _, _, _ -> fail() }, { fail() }, {},
            preferences = { settings }, postWithPreferences = { event, preferences -> posted += event to preferences })
            .accept(reminder)
        assertEquals(listOf(reminder to settings), posted)
    }
}
