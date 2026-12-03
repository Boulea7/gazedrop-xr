package dev.gazedrop.xr.spatial

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import com.pico.spatial.core.container.SpatialViewContent
import com.pico.spatial.core.ecs.AnchorComponent
import com.pico.spatial.core.ecs.AnchorEntity
import com.pico.spatial.core.ecs.Entity
import com.pico.spatial.core.ecs.ModelEntity
import com.pico.spatial.core.ecs.TransformComponent
import com.pico.spatial.core.ecs.anchor.AnchorTarget
import com.pico.spatial.core.ecs.resource.MeshResource
import com.pico.spatial.core.ecs.resource.UnlitMaterial
import com.pico.spatial.core.math.Color4
import com.pico.spatial.core.math.Vector3
import com.pico.spatial.ui.foundation.content.SpatialView
import com.pico.spatial.ui.foundation.content.SpatialViewAttachments

private const val HelpPanel = "gazedrop-location-controls"

@Composable
internal fun StageMarkScene(points: Map<String, StagePoint>, onUnavailable: () -> Unit, panel: @Composable () -> Unit) {
    val scene = remember { MarkScene() }
    val positions by rememberUpdatedState(points)
    val unavailable by rememberUpdatedState(onUnavailable)
    val help by rememberUpdatedState(panel)
    DisposableEffect(scene) { onDispose { scene.close() } }
    SpatialView(
        modifier = Modifier.fillMaxSize(),
        attachments = { AttachmentPanel(id = HelpPanel) { help() } },
        initial = { view, attachments -> scene.draw(view, attachments, positions, unavailable) },
        update = { view, attachments -> scene.draw(view, attachments, positions, unavailable) },
    )
}

private class MarkScene {
    private var view: SpatialViewContent? = null
    private var camera: AnchorEntity? = null
    private var help: Entity? = null
    private var sphere: MeshResource? = null
    private var surface: UnlitMaterial? = null
    private val dots = mutableMapOf<String, ModelEntity>()
    private var failed = false

    fun draw(content: SpatialViewContent, attachments: SpatialViewAttachments, points: Map<String, StagePoint>, unavailable: () -> Unit) {
        if (failed) return
        view = content
        try {
            val panel = attachments.entity(HelpPanel)
            if (panel != null && panel.id != help?.id) {
                val cameraAnchor = camera ?: AnchorEntity(AnchorTarget.createCameraTarget()).also {
                    camera = it
                    requireNotNull(it.components[AnchorComponent::class.java]).positionOffset = Vector3(0f, -.32f, -1.35f)
                    content.addEntity(it)
                }
                help?.let { cameraAnchor.removeChild(it) }
                check(cameraAnchor.addChild(panel))
                help = panel
            }
            for (id in dots.keys - points.keys) {
                dots.remove(id)?.let { content.removeEntity(it); it.destroy() }
            }
            for ((id, point) in points) {
                val dot = dots.getOrPut(id) {
                    val mesh = sphere ?: MeshResource.createSphere(.018f).also { sphere = it }
                    val material = surface ?: UnlitMaterial.create().also { surface = it; it.setBaseColor(Color4(.48f, .87f, 1f, 1f)) }
                    ModelEntity(mesh, material).also { content.addEntity(it) }
                }
                requireNotNull(dot.components[TransformComponent::class.java]).position = Vector3(point.x, point.y, point.z)
            }
        } catch (_: RuntimeException) {
            failed = true
            unavailable()
        } catch (_: LinkageError) {
            failed = true
            unavailable()
        }
    }

    fun close() {
        dots.values.forEach { dot -> runCatching { view?.removeEntity(dot); dot.destroy() } }
        dots.clear()
        runCatching { surface?.close() }
        runCatching { sphere?.close() }
        camera?.let { anchor ->
            help?.let { child -> runCatching { anchor.removeChild(child) } }
            runCatching { view?.removeEntity(anchor); anchor.destroy(recursively = false) }
        }
        view = null
        camera = null
        help = null
        surface = null
        sphere = null
    }
}
