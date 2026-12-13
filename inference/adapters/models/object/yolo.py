from inference import define
import inference.proto.define_pb2 as types

from ultralytics import YOLO
import cv2
import numpy as np
import base64
import logging

log = logging.getLogger("cognivision")


class ObjectDetectionModel(define.InferenceModel[list[types.ObjectDetectionData]]):
    "ObjectDetectionModel is responsible for detecting objects in an image"

    def __init__(self, name: define.AvailableModels):
        self.name = name
        self._engine: YOLO | None = None

    def load(self) -> None:
        self._engine = YOLO(self.name)
        self._engine.to("cpu")

    def is_loaded(self) -> bool:
        return self._engine is not None

    def draw_boxes(self, frame: any, detections: list[types.ObjectDetectionData]) -> bytes:
            """Draw labelled bounding boxes on the image and return it as JPEG bytes."""
    
            color = (0, 255, 0)  # OpenCV uses BGR
            font, scale = cv2.FONT_HERSHEY_SIMPLEX, 0.6
    
            for det in detections:
                x1, y1, x2, y2 = det.bbox
                cv2.rectangle(frame, (x1, y1), (x2, y2), color, 2)
    
                # filled label background, kept inside the image for boxes at the top edge
                (w, h), baseline = cv2.getTextSize(det.label, font, scale, 1)
                top = max(y1 - h - baseline, 0)
                cv2.rectangle(frame, (x1, top), (x1 + w, top + h + baseline), color, cv2.FILLED)
                cv2.putText(frame, det.label, (x1, top + h), font, scale, (0, 0, 0), 1, cv2.LINE_AA)
    
            ok, encoded = cv2.imencode(".jpg", frame)
            if not ok:
                raise ValueError("unable to encode annotated image")
    
            return encoded.tobytes()

    async def detect(self, frame: any) -> list[types.ObjectDetectionData]: # Todo: need to update the image data type.

        # check model is loaded before running
        if self._engine is None:
            raise RuntimeError(f"unable to detect model not loaded: {self.name}")

        results = self._engine(frame, verbose=False)

        # create a var for storing result.
        final_result: list[types.ObjectDetectionData] = []

        for r in results:
            # Loop over the detected objects
            for box in r.boxes:
                # get the bounding coordinates
                x1, y1, x2, y2 = map(int, box.xyxy[0].tolist())

                # get class value and extract label
                label = self._engine.names[int(box.cls[0])]

                # one of the result
                result = types.ObjectDetectionData(label=label, bbox=(x1, y1, x2, y2))

                # store in our data structure
                final_result.append(result)

        return final_result
